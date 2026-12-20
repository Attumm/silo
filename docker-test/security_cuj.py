#!/usr/bin/env python3
"""
Black-Box CLI Security, Lifecycle & Standalone Mode E2E Verification Suite:
  - CUJ 6: Public HTTPS Read-Only Showcase + Safe Guest Drop-Box (-readonly=true -inbox=true + native TLS)
  - CUJ 7: Authenticated Publishing & Background Cycle Refresh/Stability (-apikey + -sync=1)
  - CUJ 3 (Step 1): One-Shot CLI Media Enrichment (-enrich=true exit 0 + ShadowMeta + 0 sidecar leaks)
  - Section 5: Lowercase Environment Variable Fallback & CLI Flag Override Precedence
  - CUJ 5 (Step 3) & Isolation: On-the-fly ?as= MIME/WebVTT overrides + /api/desktop/* 404 isolation

Operates 100% black-box against any compiled `silo` CLI binary executed from /tmp outside the repo tree.
"""
from __future__ import annotations

import argparse
import http.client
import io
import json
import os
import pathlib
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid


def step(msg: str) -> None:
    print(f"\n=== [SECURITY & CLI CUJ] {msg} ===", flush=True)


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def build_multipart(field_name: str, filename: str, payload: bytes, extra_fields: dict[str, str] | None = None) -> tuple[bytes, str]:
    boundary = f"----SiloE2EBoundary{uuid.uuid4().hex}"
    buf = io.BytesIO()
    if extra_fields:
        for k, v in extra_fields.items():
            buf.write(f"--{boundary}\r\n".encode())
            buf.write(f'Content-Disposition: form-data; name="{k}"\r\n\r\n'.encode())
            buf.write(v.encode() + b"\r\n")
    buf.write(f"--{boundary}\r\n".encode())
    buf.write(f'Content-Disposition: form-data; name="{field_name}"; filename="{filename}"\r\n'.encode())
    buf.write(b"Content-Type: application/octet-stream\r\n\r\n")
    buf.write(payload + b"\r\n")
    buf.write(f"--{boundary}--\r\n".encode())
    return buf.getvalue(), f"multipart/form-data; boundary={boundary}"


def http_request(
    base_url: str,
    path: str,
    method: str = "GET",
    headers: dict[str, str] | None = None,
    body: bytes | None = None,
    ssl_ctx: ssl.SSLContext | None = None,
) -> tuple[int, dict[str, str], bytes]:
    req = urllib.request.Request(f"{base_url}{path}", data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=10, context=ssl_ctx) as resp:
            hdrs = {k.lower(): v for k, v in resp.headers.items()}
            return resp.status, hdrs, resp.read()
    except urllib.error.HTTPError as e:
        hdrs = {k.lower(): v for k, v in e.headers.items()}
        return e.code, hdrs, e.read()


class SiloProcess:
    def __init__(self, bin_path: str, args: list[str], env_overrides: dict[str, str] | None = None, cwd: str | None = None):
        self.bin_path = bin_path
        self.args = args
        self.env = os.environ.copy()
        # Strip any ambient silo env vars (case-insensitively so Windows never sees duplicate-case keys)
        silo_keys = {
            "base", "host", "sync", "readonly", "inbox", "apikey", "cors",
            "remux", "dlna", "dlna-name", "subsonic", "webdav", "s3-api",
            "probe", "enrich", "external-url", "tls-cert", "tls-key", "backend",
        }
        for existing_key in list(self.env):
            if existing_key.lower() in silo_keys:
                self.env.pop(existing_key, None)
        if env_overrides:
            self.env.update(env_overrides)
        self.cwd = cwd or tempfile.gettempdir()
        self.proc: subprocess.Popen[bytes] | None = None

    def __enter__(self) -> "SiloProcess":
        self.proc = subprocess.Popen(
            [self.bin_path, *self.args],
            env=self.env,
            cwd=self.cwd,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        return self

    def wait_ready(self, base_url: str, ssl_ctx: ssl.SSLContext | None = None, timeout_sec: float = 10.0) -> None:
        deadline = time.monotonic() + timeout_sec
        last_err = ""
        while time.monotonic() < deadline:
            if self.proc and self.proc.poll() is not None:
                out = self.proc.stdout.read().decode("utf-8", "replace") if self.proc.stdout else ""
                raise RuntimeError(f"silo exited prematurely ({self.proc.returncode}):\n{out}")
            try:
                st, _, raw = http_request(base_url, "/health", ssl_ctx=ssl_ctx)
                if st == 200:
                    hj = json.loads(raw.decode("utf-8"))
                    if hj.get("status") == "ok" and int(hj.get("lastCycle", 0)) > 0:
                        return
            except Exception as exc:
                last_err = str(exc)
            time.sleep(0.1)
        raise RuntimeError(f"Timed out waiting for silo at {base_url}/health ({last_err})")

    def __exit__(self, exc_type, exc, tb) -> None:
        if not self.proc:
            return
        if self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=3)
        if self.proc.stdout:
            self.proc.stdout.close()


def generate_self_signed_cert(cert_dir: pathlib.Path) -> tuple[pathlib.Path, pathlib.Path]:
    cert_path = cert_dir / "cert.pem"
    key_path = cert_dir / "key.pem"
    openssl_bin = shutil.which("openssl")
    if not openssl_bin:
        raise RuntimeError("openssl is required on PATH for CUJ 6 native TLS verification")
    res = subprocess.run(
        [
            openssl_bin, "req", "-x509", "-newkey", "rsa:2048", "-nodes",
            "-keyout", str(key_path), "-out", str(cert_path),
            "-days", "1", "-subj", "/CN=127.0.0.1",
            "-addext", "subjectAltName=IP:127.0.0.1,DNS:localhost",
        ],
        capture_output=True,
        text=True,
    )
    if res.returncode != 0:
        raise RuntimeError(f"openssl req failed ({res.returncode}): {res.stderr}")
    return cert_path, key_path


def test_cuj6_https_readonly_and_inbox(silo_bin: str) -> None:
    step("CUJ 6: Native HTTPS + Read-Only Protection + Write-Only Guest Drop-Box (/inbox/)")
    with tempfile.TemporaryDirectory(prefix="silo-cuj6-") as tmp:
        root = pathlib.Path(tmp)
        data_dir = root / "archive"
        data_dir.mkdir()
        (data_dir / "existing.txt").write_bytes(b"immutable-archive-file")

        cert_path, key_path = generate_self_signed_cert(root)
        port = free_port()
        base_url = f"https://127.0.0.1:{port}"
        ssl_ctx = ssl.create_default_context(cafile=str(cert_path))

        with SiloProcess(
            silo_bin,
            [
                f"-base={data_dir}",
                f"-host=127.0.0.1:{port}",
                "-readonly=true",
                "-inbox=true",
                "-s3-api=true",
                f"-tls-cert={cert_path}",
                f"-tls-key={key_path}",
            ],
        ) as sp:
            sp.wait_ready(base_url, ssl_ctx=ssl_ctx)

            # 1. Existing file readable over verified TLS
            st, _, body = http_request(base_url, "/content/%2Fexisting.txt", ssl_ctx=ssl_ctx)
            assert st == 200 and body == b"immutable-archive-file", f"Unexpected content over HTTPS: {st} {body!r}"

            # 2. Normal upload, DELETE, and S3 PUT/DELETE must all be blocked in -readonly=true mode
            mp_body, mp_ct = build_multipart("uploadfile", "evil.txt", b"nope")
            st_up, _, _ = http_request(base_url, "/upload/", method="POST", headers={"Content-Type": mp_ct}, body=mp_body, ssl_ctx=ssl_ctx)
            assert st_up in (401, 403, 405), f"Expected /upload/ blocked under -readonly=true, got {st_up}"

            st_del, _, _ = http_request(base_url, "/delete/%2Fexisting.txt", method="DELETE", ssl_ctx=ssl_ctx)
            assert st_del in (401, 403, 405), f"Expected /delete/ blocked under -readonly=true, got {st_del}"

            st_cdel, _, _ = http_request(base_url, "/content/%2Fexisting.txt", method="DELETE", ssl_ctx=ssl_ctx)
            assert st_cdel in (401, 403, 405), f"Expected DELETE /content/ blocked under -readonly=true, got {st_cdel}"

            st_s3put, _, _ = http_request(base_url, "/s3/silo/evil.txt", method="PUT", body=b"nope", ssl_ctx=ssl_ctx)
            assert st_s3put in (401, 403, 405), f"Expected S3 PUT blocked under -readonly=true, got {st_s3put}"

            # 3. Guest drop-box /inbox/ succeeds and never overwrites earlier drops
            drop1, ct1 = build_multipart("uploadfile", "existing.txt", b"guest-drop-1")
            st_in1, _, raw1 = http_request(base_url, "/inbox/?user=alice", method="POST", headers={"Content-Type": ct1}, body=drop1, ssl_ctx=ssl_ctx)
            assert st_in1 == 201, f"Expected /inbox/ 201 Created, got {st_in1}: {raw1!r}"

            drop2, ct2 = build_multipart("uploadfile", "existing.txt", b"guest-drop-2")
            st_in2, _, raw2 = http_request(base_url, "/inbox/?user=alice", method="POST", headers={"Content-Type": ct2}, body=drop2, ssl_ctx=ssl_ctx)
            assert st_in2 == 201, f"Expected second /inbox/ drop 201 Created, got {st_in2}: {raw2!r}"
            j2 = json.loads(raw2.decode("utf-8"))
            assert j2["Filename"] == "existing (1).txt", f"Expected non-overwriting unique inbox filename, got {j2}"

            # Verify archive root file untouched and both drops isolated inside inbox/alice/
            assert (data_dir / "existing.txt").read_bytes() == b"immutable-archive-file"
            assert (data_dir / "inbox" / "alice" / "existing.txt").read_bytes() == b"guest-drop-1"
            assert (data_dir / "inbox" / "alice" / "existing (1).txt").read_bytes() == b"guest-drop-2"

            # 4. Path traversal probes rejected
            for bad in ("/content/..%2F..%2Fetc%2Fpasswd", "/content/%2e%2e%2fetc%2fpasswd"):
                st_bad, _, _ = http_request(base_url, bad, ssl_ctx=ssl_ctx)
                assert st_bad in (400, 404), f"Expected traversal {bad} rejected 400/404, got {st_bad}"

    print("  [OK] CUJ 6 passed (HTTPS TLS + read-only enforcement + non-overwriting /inbox/ + traversal rejection)")


def test_cuj7_apikey_and_cycle_stability(silo_bin: str) -> None:
    step("CUJ 7: API-Key Write Auth + Background Sync Cycle Advance & Idle Stability")
    with tempfile.TemporaryDirectory(prefix="silo-cuj7-") as tmp:
        data_dir = pathlib.Path(tmp)
        (data_dir / "seed.txt").write_bytes(b"seed")
        port = free_port()
        base_url = f"http://127.0.0.1:{port}"

        with SiloProcess(
            silo_bin,
            [
                f"-base={data_dir}",
                f"-host=127.0.0.1:{port}",
                "-readonly=false",
                "-apikey=cuj7-secret-key",
                "-sync=1",
            ],
        ) as sp:
            sp.wait_ready(base_url)

            st_c1, _, raw_c1 = http_request(base_url, "/cycle/")
            assert st_c1 == 200
            c1 = int(json.loads(raw_c1.decode("utf-8")))
            assert c1 > 0

            # 1. Unauthenticated and wrong-key uploads must fail 401
            mp_unauth, ct_unauth = build_multipart("uploadfile", "unauth.txt", b"denied")
            st_no, _, _ = http_request(base_url, "/upload/", method="POST", headers={"Content-Type": ct_unauth}, body=mp_unauth)
            assert st_no == 401, f"Expected 401 without API key, got {st_no}"

            st_bad, _, _ = http_request(
                base_url, "/upload/", method="POST",
                headers={"Content-Type": ct_unauth, "X-API-Key": "wrong-key"},
                body=mp_unauth,
            )
            assert st_bad == 401, f"Expected 401 with wrong API key, got {st_bad}"

            # 2. Upload with X-API-Key and Authorization: Bearer
            mp_ok1, ct_ok1 = build_multipart("uploadfile", "published_one.txt", b"hello-apikey")
            st_ok1, _, _ = http_request(
                base_url, "/upload/", method="POST",
                headers={"Content-Type": ct_ok1, "X-API-Key": "cuj7-secret-key"},
                body=mp_ok1,
            )
            assert st_ok1 == 201, f"Expected 201 with X-API-Key, got {st_ok1}"

            mp_ok2, ct_ok2 = build_multipart("uploadfile", "published_two.txt", b"hello-bearer")
            st_ok2, _, _ = http_request(
                base_url, "/upload/", method="POST",
                headers={"Content-Type": ct_ok2, "Authorization": "Bearer cuj7-secret-key"},
                body=mp_ok2,
            )
            assert st_ok2 == 201, f"Expected 201 with Bearer token, got {st_ok2}"

            # 3. Wait for background 1s sync loop to advance Cycle and expose both files in Snapshot
            c2 = c1
            deadline = time.monotonic() + 5.0
            while time.monotonic() < deadline:
                _, _, raw_cx = http_request(base_url, "/cycle/")
                c2 = int(json.loads(raw_cx.decode("utf-8")))
                if c2 > c1:
                    break
                time.sleep(0.15)
            assert c2 > c1, f"Expected Cycle to advance after upload (c1={c1}, c2={c2})"

            st_l, _, raw_l = http_request(base_url, "/list/?q=published_")
            items = json.loads(raw_l.decode("utf-8"))
            names = sorted(it["Name"] for it in items)
            assert names == ["published_one.txt", "published_two.txt"], f"Unexpected indexed items: {names}"

            # 4. Idle stability: across >1 full sync tick with zero disk mutations, Cycle MUST NOT advance
            time.sleep(1.4)
            _, _, raw_c3 = http_request(base_url, "/cycle/")
            c3 = int(json.loads(raw_c3.decode("utf-8")))
            assert c3 == c2, f"Cycle advanced on unchanged storage! c2={c2}, c3={c3}"

    print("  [OK] CUJ 7 passed (X-API-Key + Bearer auth, background Cycle advance, idle Cycle stability)")


def test_oneshot_enrich_and_overrides(silo_bin: str) -> None:
    step("CUJ 3/5 & Isolation: One-Shot -enrich=true, Env-Var Precedence, ?as= Overrides & /api/desktop/* 404")
    with tempfile.TemporaryDirectory(prefix="silo-enrich-") as tmp:
        data_dir = pathlib.Path(tmp)
        music_dir = data_dir / "Album"
        music_dir.mkdir()

        # Extensionless raw capture + SRT subtitle for ?as= tests
        (data_dir / "raw_capture_01").write_bytes(b"\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
        (data_dir / "movie.srt").write_text("1\n00:00:01,250 --> 00:00:03,500\nSubtitles work!\n", encoding="utf-8")

        has_ffmpeg = shutil.which("ffmpeg") is not None and shutil.which("ffprobe") is not None
        if has_ffmpeg:
            cover_tmp = data_dir / "tmp_cover.jpg"
            subprocess.run(
                ["ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64", "-frames:v", "1", str(cover_tmp)],
                check=True,
            )
            mp3_path = music_dir / "07_TestTrack.mp3"
            subprocess.run(
                [
                    "ffmpeg", "-y", "-loglevel", "error",
                    "-f", "lavfi", "-i", "sine=frequency=440:duration=2",
                    "-i", str(cover_tmp),
                    "-map", "0:a", "-map", "1:v", "-c:a", "libmp3lame", "-b:a", "128k",
                    "-c:v", "copy", "-id3v2_version", "3", "-disposition:v:0", "attached_pic",
                    "-metadata", "title=Discovery Track",
                    "-metadata", "artist=Silo Artist",
                    "-metadata", "album=Silo Album",
                    "-metadata", "track=7/10",
                    str(mp3_path),
                ],
                check=True,
            )
            cover_tmp.unlink()

            # Run one-shot -enrich=true and prove it exits 0 cleanly without starting an HTTP listener
            res = subprocess.run(
                [silo_bin, f"-base={data_dir}", "-enrich=true"],
                cwd=tempfile.gettempdir(),
                capture_output=True,
                text=True,
                timeout=20,
            )
            assert res.returncode == 0, f"-enrich=true exited {res.returncode}: {res.stdout}\n{res.stderr}"
            assert (music_dir / "07_TestTrack.mp3.meta.json").is_file(), "Missing .meta.json sidecar from -enrich=true"
            assert (music_dir / "07_TestTrack.mp3.cover.jpg").is_file(), "Missing .cover.jpg sidecar from -enrich=true"

        # 1. Boot purely via lowercase environment variables (0 CLI flags!) from /tmp
        port = free_port()
        base_url = f"http://127.0.0.1:{port}"
        with SiloProcess(
            silo_bin,
            [],
            env_overrides={
                "base": str(data_dir),
                "host": f"127.0.0.1:{port}",
                "readonly": "true",
                "cors": "https://cors.silo.test",
                "external-url": "https://ext.silo.test",
            },
        ) as sp:
            sp.wait_ready(base_url)

            # Verify CORS env var + external-url env var + readonly env var
            st_l, hdrs_l, raw_l = http_request(base_url, "/list/")
            assert st_l == 200
            assert hdrs_l.get("access-control-allow-origin") == "https://cors.silo.test", f"Missing CORS header: {hdrs_l}"
            listing_txt = raw_l.decode("utf-8")
            items = json.loads(listing_txt)
            leaked = [i["Name"] for i in items if i["Name"].endswith((".meta.json", ".cover.jpg"))]
            assert not leaked, f"Sidecar files leaked as catalog items in /list/: {leaked}"
            if has_ffmpeg:
                mp3_items = [i for i in items if i["Name"] == "07_TestTrack.mp3"]
                assert len(mp3_items) == 1 and mp3_items[0].get("Meta", {}).get("Artist") == "Silo Artist", f"Missing enriched Meta: {mp3_items}"

            st_m3u, _, raw_m3u = http_request(base_url, "/list/m3u/")
            assert st_m3u == 200 and b"https://ext.silo.test/content/" in raw_m3u, f"external-url env ignored in M3U: {raw_m3u!r}"

            mp_ro, ct_ro = build_multipart("uploadfile", "blocked.txt", b"x")
            st_ro, _, _ = http_request(base_url, "/upload/", method="POST", headers={"Content-Type": ct_ro}, body=mp_ro)
            assert st_ro == 403, f"Expected readonly=true env var to block /upload/ with 403, got {st_ro}"

            # Verify ?as= MIME & WebVTT overrides
            st_asv, hdr_asv, _ = http_request(base_url, "/content/%2Fraw_capture_01?as=video")
            assert st_asv == 200 and hdr_asv.get("content-type", "").startswith("video/mp4"), f"?as=video failed: {st_asv} {hdr_asv}"

            st_asa, hdr_asa, _ = http_request(base_url, "/content/%2Fraw_capture_01?as=audio/flac")
            assert st_asa == 200 and hdr_asa.get("content-type", "").startswith("audio/flac"), f"?as=audio/flac failed: {st_asa} {hdr_asa}"

            st_vtt, hdr_vtt, raw_vtt = http_request(base_url, "/content/%2Fmovie.srt?as=vtt")
            assert st_vtt == 200 and "text/vtt" in hdr_vtt.get("content-type", ""), f"?as=vtt headers failed: {hdr_vtt}"
            assert raw_vtt.startswith(b"WEBVTT") and b"00:00:01.250 --> 00:00:03.500" in raw_vtt, f"?as=vtt body invalid: {raw_vtt!r}"

            # Verify Desktop control-plane API is 404 on CLI server
            for dp in ("/api/desktop/status", "/api/desktop/ping"):
                st_dp, _, _ = http_request(base_url, dp)
                assert st_dp == 404, f"CLI binary unexpectedly exposed {dp} (HTTP {st_dp})!"

        # 2. Verify CLI flag overrides lowercase env var (readonly=true in env, -readonly=false on CLI)
        port2 = free_port()
        base_url2 = f"http://127.0.0.1:{port2}"
        with SiloProcess(
            silo_bin,
            ["-readonly=false"],
            env_overrides={
                "base": str(data_dir),
                "host": f"127.0.0.1:{port2}",
                "readonly": "true",
            },
        ) as sp2:
            sp2.wait_ready(base_url2)
            mp_ov, ct_ov = build_multipart("uploadfile", "override_ok.txt", b"cli-wins")
            st_ov, _, _ = http_request(base_url2, "/upload/", method="POST", headers={"Content-Type": ct_ov}, body=mp_ov)
            assert st_ov == 201, f"Expected CLI -readonly=false to override env readonly=true, got {st_ov}"

    print("  [OK] One-shot -enrich=true, lowercase env vars, CLI flag precedence, ?as= overrides & /api/desktop/* 404 passed")


def run_all(silo_bin: str) -> None:
    bin_abs = str(pathlib.Path(silo_bin).resolve())
    assert pathlib.Path(bin_abs).is_file(), f"silo binary not found: {bin_abs}"
    test_cuj6_https_readonly_and_inbox(bin_abs)
    test_cuj7_apikey_and_cycle_stability(bin_abs)
    test_oneshot_enrich_and_overrides(bin_abs)
    print("\n==================================================================")
    print(f"ALL CLI SECURITY, LIFECYCLE & STANDALONE CUJS PASSED ({bin_abs})")
    print("==================================================================", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Run black-box CLI Security & Standalone CUJs")
    parser.add_argument("--bin", default=os.environ.get("SILO_BIN", "/app/silo"), help="Path to compiled silo CLI binary")
    parsed = parser.parse_args()
    run_all(parsed.bin)
