package main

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
)

const coverSidecarSuffix = ".cover.jpg"

func hasFFprobe() bool {
	_, err := exec.LookPath("ffprobe")
	return err == nil
}

func isProbeableMediaExt(ext string) bool {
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

func lookupTagCI(tags map[string]string, keys ...string) string {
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

func parseSlashNumber(raw string) int {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, '/'); idx >= 0 {
		raw = raw[:idx]
	}
	n, _ := strconv.Atoi(strings.TrimSpace(raw))
	return n
}

func parseYearPrefix(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 4 {
		if y, err := strconv.Atoi(raw[:4]); err == nil && y >= 1000 && y <= 2999 {
			return y
		}
	}
	return 0
}

func inferDLNAProfile(ext, vCodec, aCodec string, w, h int) string {
	ext = strings.ToLower(ext)
	vc := strings.ToLower(vCodec)
	ac := strings.ToLower(aCodec)
	switch ext {
	case ".mp3":
		return "MP3"
	case ".jpg", ".jpeg":
		if w <= 640 && h <= 480 {
			return "JPEG_SM"
		}
		if w <= 1024 && h <= 768 {
			return "JPEG_MED"
		}
		return "JPEG_LRG"
	case ".png":
		return "PNG_LRG"
	case ".mkv":
		return "MATROSKA"
	case ".avi":
		return "AVI"
	case ".mp4", ".m4v", ".mov":
		if vc == "h264" || vc == "avc1" {
			if h > 720 || w > 1280 {
				return "AVC_MP4_MP_HD_1080i_AAC"
			}
			return "AVC_MP4_MP_HD_720p_AAC"
		}
	case ".m4a", ".aac":
		if ac == "aac" {
			return "AAC_ISO_320"
		}
	}
	return ""
}

// enrichLocalArchive scans baseDir with ffprobe/ffmpeg and writes/updates <file>.meta.json
// (+ <file>.cover.jpg when embedded APIC/PICTURE cover art is present).
func enrichLocalArchive(ctx context.Context, baseDir string) (int, error) {
	if !hasFFprobe() {
		return 0, nil
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return 0, err
	}
	canExtractCover := hasFFmpeg()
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
		if strings.HasSuffix(name, shadowSuffix) || strings.HasSuffix(name, coverSidecarSuffix) {
			return nil
		}
		ext := filepath.Ext(name)
		if !isProbeableMediaExt(ext) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}

		metaPath := p + shadowSuffix
		var existing ShadowMeta
		if raw, err := os.ReadFile(metaPath); err == nil {
			if json.Unmarshal(raw, &existing) == nil {
				if existing.SourceSize == info.Size() && existing.SourceMtime == info.ModTime().Unix() &&
					(existing.DurationSec > 0 || existing.Width > 0 || existing.Track > 0) {
					return nil
				}
			}
		}

		meta, hasEmbeddedPic, ok := probeMediaFile(ctx, p, ext)
		if !ok {
			return nil
		}

		// Preserve user-authored ShadowMeta fields if present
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
			coverPath := p + coverSidecarSuffix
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

func probeMediaFile(ctx context.Context, fullPath, ext string) (ShadowMeta, bool, bool) {
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", fullPath)
	out, err := cmd.Output()
	if err != nil {
		return ShadowMeta{}, false, false
	}
	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return ShadowMeta{}, false, false
	}

	var m ShadowMeta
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

	m.Title = lookupTagCI(mergedTags, "title")
	m.Artist = lookupTagCI(mergedTags, "artist", "album_artist", "albumartist")
	m.Album = lookupTagCI(mergedTags, "album")
	m.Genre = lookupTagCI(mergedTags, "genre")
	m.Track = parseSlashNumber(lookupTagCI(mergedTags, "track", "tracknumber"))
	m.Disc = parseSlashNumber(lookupTagCI(mergedTags, "disc", "discnumber", "tpos"))
	m.Year = parseYearPrefix(lookupTagCI(mergedTags, "date", "year", "tdrc", "tyer"))
	m.DLNAProfile = inferDLNAProfile(ext, m.VideoCodec, m.AudioCodec, m.Width, m.Height)

	return m, hasAttachedPic, true
}
