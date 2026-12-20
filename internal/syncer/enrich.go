package syncer

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
)

func IsProbeableMediaExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp3", ".flac", ".m4a", ".ogg", ".opus", ".wav", ".aac",
		".mp4", ".mkv", ".webm", ".avi", ".mov", ".m4v",
		".jpg", ".jpeg", ".png":
		return true
	}
	return false
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType   string            `json:"codec_type"`
		CodecName   string            `json:"codec_name"`
		Profile     string            `json:"profile"`
		Width       int               `json:"width"`
		Height      int               `json:"height"`
		Duration    string            `json:"duration"`
		BitRate     string            `json:"bit_rate"`
		Tags        map[string]string `json:"tags"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

func LookupTagCI(tags map[string]string, keys ...string) string {
	if len(tags) == 0 {
		return ""
	}
	for _, want := range keys {
		for k, v := range tags {
			if strings.EqualFold(k, want) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func ParseSlashNumber(raw string) int {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, '/'); idx >= 0 {
		raw = raw[:idx]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(raw))
	return n
}

func ParseYearPrefix(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 4 {
		if y, err := strconv.Atoi(raw[:4]); err == nil && y >= 1000 && y <= 2999 {
			return y
		}
	}
	return 0
}

// EnrichLocalArchive scans baseDir with ffprobe/ffmpeg and writes/updates <file>.meta.json
// (+ <file>.cover.jpg when embedded APIC/PICTURE cover art is present).
func EnrichLocalArchive(ctx context.Context, baseDir string) (int, error) {
	if !config.HasFFprobe() {
		return 0, nil
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return 0, err
	}
	canExtractCover := config.HasFFmpeg()
	enriched := 0

	err = filepath.WalkDir(absBase, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		name := d.Name()
		if catalog.IsSidecarName(name) {
			return nil
		}
		ext := filepath.Ext(name)
		if !IsProbeableMediaExt(ext) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}

		metaPath := p + catalog.ShadowSuffix
		var existing catalog.ShadowMeta
		if raw, err := os.ReadFile(metaPath); err == nil {
			if json.Unmarshal(raw, &existing) == nil {
				if existing.SourceSize == info.Size() && existing.SourceMtime == info.ModTime().Unix() &&
					(existing.DurationSec > 0 || existing.Width > 0 || existing.Track > 0) {
					return nil
				}
			}
		}

		meta, hasEmbeddedPic, ok := ProbeMediaFile(ctx, p, ext)
		if !ok {
			return nil
		}

		if existing.Title != "" && meta.Title == "" {
			meta.Title = existing.Title
		}
		if existing.Description != "" {
			meta.Description = existing.Description
		}
		if len(existing.Tags) > 0 {
			meta.Tags = existing.Tags
		}
		if existing.SHA256 != "" {
			meta.SHA256 = existing.SHA256
		}
		meta.SourceSize = info.Size()
		meta.SourceMtime = info.ModTime().Unix()

		if hasEmbeddedPic && canExtractCover {
			coverPath := p + catalog.CoverSidecarSuffix
			cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-loglevel", "error", "-i", p, "-an", "-vcodec", "mjpeg", "-vframes", "1", coverPath)
			if cmd.Run() == nil {
				relOS, relErr := filepath.Rel(absBase, coverPath)
				if relErr == nil {
					meta.CoverArt = "/" + strings.TrimLeft(filepath.ToSlash(relOS), "/")
				}
			}
		}

		outBytes, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			return nil
		}
		tmp := metaPath + ".tmp"
		if err := os.WriteFile(tmp, outBytes, 0o644); err == nil {
			_ = os.Rename(tmp, metaPath)
			enriched++
		}
		return nil
	})
	if err != nil {
		log.Printf("enrich: walk error: %v", err)
	}
	return enriched, err
}

func ProbeMediaFile(ctx context.Context, fullPath, ext string) (catalog.ShadowMeta, bool, bool) {
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", fullPath)
	out, err := cmd.Output()
	if err != nil {
		return catalog.ShadowMeta{}, false, false
	}
	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return catalog.ShadowMeta{}, false, false
	}

	var m catalog.ShadowMeta
	if dur, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && dur > 0 {
		m.DurationSec = dur
	}
	if br, err := strconv.ParseInt(parsed.Format.BitRate, 10, 64); err == nil && br > 0 {
		m.BitrateKbps = int(br / 1000)
	}

	hasAttachedPic := false
	mergedTags := make(map[string]string)
	for k, v := range parsed.Format.Tags {
		mergedTags[k] = v
	}

	for _, st := range parsed.Streams {
		if st.Disposition.AttachedPic == 1 {
			hasAttachedPic = true
			continue
		}
		for k, v := range st.Tags {
			if _, exists := mergedTags[k]; !exists {
				mergedTags[k] = v
			}
		}
		switch st.CodecType {
		case "video":
			if m.VideoCodec == "" {
				m.VideoCodec = st.CodecName
			}
			if st.Width > m.Width {
				m.Width = st.Width
			}
			if st.Height > m.Height {
				m.Height = st.Height
			}
			if m.DurationSec == 0 {
				if d, err := strconv.ParseFloat(st.Duration, 64); err == nil && d > 0 {
					m.DurationSec = d
				}
			}
		case "audio":
			if m.AudioCodec == "" {
				m.AudioCodec = st.CodecName
			}
			if m.DurationSec == 0 {
				if d, err := strconv.ParseFloat(st.Duration, 64); err == nil && d > 0 {
					m.DurationSec = d
				}
			}
			if m.BitrateKbps == 0 {
				if br, err := strconv.ParseInt(st.BitRate, 10, 64); err == nil && br > 0 {
					m.BitrateKbps = int(br / 1000)
				}
			}
		}
	}

	m.Title = LookupTagCI(mergedTags, "title")
	m.Artist = LookupTagCI(mergedTags, "artist", "album_artist", "albumartist")
	m.Album = LookupTagCI(mergedTags, "album")
	m.Genre = LookupTagCI(mergedTags, "genre")
	m.Track = ParseSlashNumber(LookupTagCI(mergedTags, "track", "tracknumber"))
	m.Disc = ParseSlashNumber(LookupTagCI(mergedTags, "disc", "discnumber", "tpos"))
	m.Year = ParseYearPrefix(LookupTagCI(mergedTags, "date", "year", "tdrc", "tyer"))
	m.DLNAProfile = catalog.InferDLNAProfile(ext, m.VideoCodec, m.AudioCodec, m.Width, m.Height)

	return m, hasAttachedPic, true
}
