package catalog

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Attumm/silo/internal/pathutil"
)

const (
	ShadowSuffix       = ".meta.json"
	CoverSidecarSuffix = ".cover.jpg"
)

func IsSidecarName(name string) bool {
	return strings.HasSuffix(name, ShadowSuffix) || strings.HasSuffix(name, CoverSidecarSuffix)
}

func InferDLNAProfile(ext, vCodec, aCodec string, w, h int) string {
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

// CacheMap maps a relative key ("/dir/name") to its File.
type CacheMap map[string]*File
type ListFiles []ListFile

type ErrorMsg struct {
	Error      string
	Reason     string
	HTTPStatus int
}

type UploadSuccesResponse struct {
	Message     string
	Filename    string
	ContentURL  string
	Directories []string
}

type ShadowMeta struct {
	Title       string   `json:"Title,omitempty"`
	Description string   `json:"Description,omitempty"`
	Tags        []string `json:"Tags,omitempty"`
	SHA256      string   `json:"SHA256,omitempty"`
	Artist      string   `json:"Artist,omitempty"`
	Album       string   `json:"Album,omitempty"`
	Genre       string   `json:"Genre,omitempty"`
	Track       int      `json:"Track,omitempty"`
	Disc        int      `json:"Disc,omitempty"`
	Year        int      `json:"Year,omitempty"`
	DurationSec float64  `json:"DurationSec,omitempty"`
	Width       int      `json:"Width,omitempty"`
	Height      int      `json:"Height,omitempty"`
	BitrateKbps int      `json:"BitrateKbps,omitempty"`
	VideoCodec  string   `json:"VideoCodec,omitempty"`
	AudioCodec  string   `json:"AudioCodec,omitempty"`
	DLNAProfile string   `json:"DLNAProfile,omitempty"`
	CoverArt    string   `json:"CoverArt,omitempty"`
	SourceSize  int64    `json:"SourceSize,omitempty"`
	SourceMtime int64    `json:"SourceMtime,omitempty"`
}

type File struct {
	Name        string
	Size        int64
	AbsPath     string
	RelPath     string
	IsDir       bool
	ModDate     int64
	ContentType string
	ETag        string
	MetaETag    string
	StorageKey  string
	Meta        *ShadowMeta
	CoverFile   *File
}

type ListFile struct {
	Name        string
	ModDate     int64
	SizeBytes   string
	IsDir       bool
	ContentType string
	Directories []string
	DetailURL   string
	ContentURL  string
	VideoURL    string
	ViewURL     string
	VlcURL      string
	SubtitleURL string
	ChildCount  int         `json:",omitempty"`
	Meta        *ShadowMeta `json:",omitempty"`
}

type ListFileGrouped struct {
	Name        string
	ModDate     int64
	SizeBytes   string
	IsDir       bool
	ContentType string
	Directories []string
	DetailURL   string
	ContentURL  string
	VideoURL    string
	ViewURL     string
	VlcURL      string
	SubtitleURL string
	Meta        *ShadowMeta `json:",omitempty"`
	Grouped     []*ListFileGrouped
}

func dirJoinKey(dirs []string) string {
	return strings.Join(dirs, "/")
}

func ListFileToGrouped(items []ListFile) *ListFileGrouped {
	topLevel := &ListFileGrouped{
		Name:        "topLevel",
		ModDate:     1,
		SizeBytes:   "1",
		IsDir:       true,
		Directories: []string{},
		Grouped:     []*ListFileGrouped{},
	}

	dirs := make(map[string]*ListFileGrouped)
	groupedItems := make([]*ListFileGrouped, 0, len(items))
	for _, item := range items {
		itemGrouped := item.ListFileGrouped()
		groupedItems = append(groupedItems, itemGrouped)

		if itemGrouped.IsDir {
			parent := dirJoinKey(itemGrouped.Directories)
			var key string
			if parent == "" {
				key = itemGrouped.Name
			} else {
				key = parent + "/" + itemGrouped.Name
			}
			dirs[key] = itemGrouped
		}
	}

	for _, item := range groupedItems {
		parentKey := dirJoinKey(item.Directories)
		if parentKey == "" {
			topLevel.Grouped = append(topLevel.Grouped, item)
			continue
		}
		dirItem := dirs[parentKey]
		if dirItem == nil {
			dirItem = topLevel
		}
		dirItem.Grouped = append(dirItem.Grouped, item)
	}
	return topLevel
}

func (f File) FullPath() string {
	return filepath.Join(f.AbsPath, f.Name)
}

func (f File) RelativePath() string {
	return path.Join("/", filepath.ToSlash(f.RelPath), f.Name)
}

func (f File) URLEncoded() string {
	return url.PathEscape(f.RelativePath())
}

func (f File) URLFor(s string) string {
	return "/" + s + "/" + f.URLEncoded()
}

func DetectContentTypeByNameOrHeader(name string, header []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".mkv":
		return "video/x-matroska"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".avi":
		return "video/x-msvideo"
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".srt":
		return "application/x-subrip"
	case ".vtt":
		return "text/vtt"
	case ".epub":
		return "application/epub+zip"
	case ".cbz":
		return "application/vnd.comicbook+zip"
	case ".cbr":
		return "application/vnd.comicbook-rar"
	}
	if extType := mime.TypeByExtension(ext); extType != "" {
		return extType
	}
	if len(header) > 0 {
		return http.DetectContentType(header)
	}
	return "application/octet-stream"
}

func (f *File) SetContentType() {
	f.ContentType = DetectContentTypeByNameOrHeader(f.Name, nil)
}

// ListFile projects f for API responses, using snap to attach a paired subtitle.
func (f File) ListFile(snap *Snapshot) ListFile {
	lf := ListFile{
		Name:        f.Name,
		ModDate:     f.ModDate,
		SizeBytes:   strconv.FormatInt(f.Size, 10),
		IsDir:       f.IsDir,
		ContentType: f.ContentType,
		DetailURL:   f.URLFor("detail"),
		ContentURL:  f.URLFor("content"),
		VideoURL:    f.URLFor("video"),
		ViewURL:     f.URLFor("view"),
		Directories: pathutil.RemoveEmpty(strings.Split(filepath.ToSlash(f.RelPath), "/")),
		Meta:        f.Meta,
	}
	if !f.IsDir && snap != nil {
		lf.VlcURL = f.URLFor("vlc")
		if sub, ok := snap.Subtitle(&f); ok {
			lf.SubtitleURL = sub.URLFor("vtt")
		}
	}
	return lf
}

func (f ListFile) ListFileGrouped() *ListFileGrouped {
	return &ListFileGrouped{
		Name:        f.Name,
		ModDate:     f.ModDate,
		SizeBytes:   f.SizeBytes,
		IsDir:       f.IsDir,
		ContentType: f.ContentType,
		DetailURL:   f.DetailURL,
		ContentURL:  f.ContentURL,
		VideoURL:    f.VideoURL,
		ViewURL:     f.ViewURL,
		VlcURL:      f.VlcURL,
		SubtitleURL: f.SubtitleURL,
		Meta:        f.Meta,
		Directories: f.Directories,
		Grouped:     []*ListFileGrouped{},
	}
}
