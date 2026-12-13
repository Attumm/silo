#!/usr/bin/env python3
"""Render Homebrew Formula (silo.rb) and Windows Scoop Manifest (silo.json) from SHA256SUMS."""

import json
import pathlib
import sys


def parse_checksums(path: pathlib.Path) -> dict[str, str]:
    sums: dict[str, str] = {}
    for raw in path.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line:
            continue
        parts = line.split()
        if len(parts) >= 2:
            digest = parts[0]
            fname = parts[-1].lstrip("*")
            sums[fname] = digest
    return sums


def main() -> None:
    if len(sys.argv) != 4:
        raise SystemExit("usage: render_store_manifests.py <version> <SHA256SUMS> <out_dir>")

    version = sys.argv[1].lstrip("v")
    sums = parse_checksums(pathlib.Path(sys.argv[2]))
    out_dir = pathlib.Path(sys.argv[3])
    repo_url = "https://github.com/Attumm/silo"
    dl_base = f"{repo_url}/releases/download/v{version}"

    def sha(label_ext: str) -> str:
        fname = f"silo_{version}_{label_ext}"
        if fname not in sums:
            raise KeyError(f"missing {fname} in SHA256SUMS")
        return sums[fname]

    # 1. Homebrew Tap Formula (Formula/silo.rb)
    brew_dir = out_dir / "homebrew"
    brew_dir.mkdir(parents=True, exist_ok=True)
    formula = f'''class Silo < Formula
  desc "Zero-dependency Go storage and multi-protocol media server"
  homepage "{repo_url}"
  version "{version}"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "{dl_base}/silo_{version}_darwin_arm64.tar.gz"
      sha256 "{sha("darwin_arm64.tar.gz")}"
    else
      url "{dl_base}/silo_{version}_darwin_amd64.tar.gz"
      sha256 "{sha("darwin_amd64.tar.gz")}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "{dl_base}/silo_{version}_linux_arm64.tar.gz"
      sha256 "{sha("linux_arm64.tar.gz")}"
    else
      url "{dl_base}/silo_{version}_linux_amd64.tar.gz"
      sha256 "{sha("linux_amd64.tar.gz")}"
    end
  end

  def install
    bin.install "silo"
  end

  test do
    assert_match "silo v{version}", shell_output("#{{bin}}/silo -version")
  end
end
'''
    (brew_dir / "silo.rb").write_text(formula, encoding="utf-8")

    # 2. Windows Scoop Bucket Manifest (bucket/silo.json)
    scoop_dir = out_dir / "scoop"
    scoop_dir.mkdir(parents=True, exist_ok=True)
    manifest = {
        "version": version,
        "description": "Zero-dependency Go storage and multi-protocol media server",
        "homepage": repo_url,
        "license": "MIT",
        "architecture": {
            "64bit": {
                "url": f"{dl_base}/silo_{version}_windows_amd64.zip",
                "hash": sha("windows_amd64.zip"),
            },
            "arm64": {
                "url": f"{dl_base}/silo_{version}_windows_arm64.zip",
                "hash": sha("windows_arm64.zip"),
            },
        },
        "bin": "silo.exe",
        "checkver": "github",
        "autoupdate": {
            "architecture": {
                "64bit": {
                    "url": f"{repo_url}/releases/download/v$version/silo_$version_windows_amd64.zip"
                },
                "arm64": {
                    "url": f"{repo_url}/releases/download/v$version/silo_$version_windows_arm64.zip"
                },
            }
        },
    }
    (scoop_dir / "silo.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
