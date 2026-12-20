package syncer

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
)

func TestEnrichTagHelpersAndLocalArchiveWhiteBox(t *testing.T) {
	tags := map[string]string{"TITLE": "  Veridis Quo ", "TrackNumber": "11/14", "TPOS": "1/2", "TDRC": "2001-03-12"}
	if got := lookupTagCI(tags, "title"); got != "Veridis Quo" {
		t.Fatalf("lookupTagCI = %q", got)
	}
	if lookupTagCI(nil, "title") != "" || lookupTagCI(tags, "missing") != "" {
		t.Fatal("expected empty lookupTagCI")
	}
	if parseSlashNumber("11/14") != 11 || parseSlashNumber("3") != 3 || parseSlashNumber("bad") != 0 {
		t.Fatal("parseSlashNumber failed")
	}
	if parseYearPrefix("2001-03-12") != 2001 || parseYearPrefix("99") != 0 || parseYearPrefix("abcd") != 0 {
		t.Fatal("parseYearPrefix failed")
	}
	if !isProbeableMediaExt(".flac") || !isProbeableMediaExt(".MKV") || isProbeableMediaExt(".txt") {
		t.Fatal("isProbeableMediaExt mismatch")
	}

	if !config.HasFFprobe() || !config.HasFFmpeg() {
		t.Skip("ffmpeg/ffprobe not in PATH")
	}

	dir := t.TempDir()
	coverSrc := filepath.Join(dir, "tmp_cover.jpg")
	mp3Path := filepath.Join(dir, "03_Zebra.mp3")

	for _, args := range [][]string{
		{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:d=1", "-frames:v", "1", coverSrc},
		{
			"-y", "-loglevel", "error",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
			"-i", coverSrc,
			"-map", "0:a", "-map", "1:v",
			"-c:a", "libmp3lame", "-b:a", "128k",
			"-c:v", "mjpeg", "-id3v2_version", "3",
			"-metadata:s:v", "title=Album cover",
			"-metadata", "title=Zebra Track",
			"-metadata", "artist=Daft Punk",
			"-metadata", "album=Discovery",
			"-metadata", "genre=Electronic",
			"-metadata", "track=3/14",
			"-metadata", "disc=1/1",
			"-metadata", "date=2001",
			mp3Path,
		},
	} {
		cmd := exec.Command("ffmpeg", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %v failed: %v\n%s", args, err, string(out))
		}
	}
	_ = os.Remove(coverSrc)
	_ = os.WriteFile(mp3Path+catalog.ShadowSuffix, []byte(`{"Description":"Custom notes","Tags":["fav"],"SHA256":"abc"}`), 0o644)

	n1, err := EnrichLocalArchive(context.Background(), dir)
	if err != nil || n1 != 1 {
		t.Fatalf("expected 1 enriched file, got n=%d err=%v", n1, err)
	}
	n2, err := EnrichLocalArchive(context.Background(), dir)
	if err != nil || n2 != 0 {
		t.Fatalf("expected 0 re-enriched files on memoized mtime/size hit, got n=%d err=%v", n2, err)
	}

	rawMeta, err := os.ReadFile(mp3Path + catalog.ShadowSuffix)
	if err != nil {
		t.Fatalf("read .meta.json: %v", err)
	}
	var meta catalog.ShadowMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatalf("unmarshal .meta.json: %v", err)
	}
	if meta.Title != "Zebra Track" || meta.Artist != "Daft Punk" || meta.Album != "Discovery" ||
		meta.Track != 3 || meta.Disc != 1 || meta.Year != 2001 || meta.Description != "Custom notes" ||
		meta.CoverArt != "/03_Zebra.mp3.cover.jpg" {
		t.Fatalf("unexpected enriched ShadowMeta: %+v", meta)
	}
	if _, err := os.Stat(mp3Path + catalog.CoverSidecarSuffix); err != nil {
		t.Fatalf("expected .cover.jpg sidecar on disk: %v", err)
	}
}
