package main

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Global Cache Readonly for user input.
// Sync goroutine is responsible for updating the cache.
type CacheMap map[string]*File
type CacheFiles struct {
	Cycle    int64
	UpdateID uint32
	Items    CacheMap
	Mu       sync.RWMutex
}
type ListFiles []ListFile

func (c *CacheFiles) Set(k string, f *File) {
	c.Mu.Lock()
	defer c.Mu.Unlock()
	c.Items[k] = f
}

func (c *CacheFiles) Get(k string) (*File, bool) {
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	found, ok := c.Items[k]
	return found, ok
}

func (c *CacheFiles) Update(newItems CacheMap) {
	c.Mu.Lock()
	defer c.Mu.Unlock()
	c.Cycle = time.Now().UnixNano()
	c.UpdateID++
	if c.UpdateID == 0 {
		c.UpdateID = 1
	}
	c.Items = newItems
}

func (c *CacheFiles) SystemUpdateID() uint32 {
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	if c.UpdateID == 0 {
		return 1
	}
	return c.UpdateID
}

func (c *CacheFiles) Length() int {
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	return len(c.Items)
}

func (c *CacheFiles) LastCycle() int64 {
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	return c.Cycle
}

func (c *CacheFiles) LastCycleSec() int {
	return int(c.LastCycle() / 1e9)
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

// File And ListFile Structs and functions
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

func (f File) fullPath() string {
	return filepath.Join(f.AbsPath, f.Name)
}

func (f File) relativePath() string {
	return path.Join("/", filepath.ToSlash(f.RelPath), f.Name)
}

func (f File) urlEncoded() string {
	return url.PathEscape(f.relativePath())
}

func (f File) urlFor(s string) string {
	return "/" + s + "/" + f.urlEncoded()
}

func detectContentTypeByNameOrHeader(name string, header []byte) string {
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
	f.ContentType = detectContentTypeByNameOrHeader(f.Name, nil)
}

func findPairedSubtitle(c *CacheFiles, f File) (*File, bool) {
	if c == nil || f.IsDir {
		return nil, false
	}
	ext := filepath.Ext(f.Name)
	if ext == "" {
		return nil, false
	}
	switch strings.ToLower(ext) {
	case ".srt", ".vtt", ".ass":
		return nil, false
	}
	stem := strings.TrimSuffix(f.Name, ext)
	dirPrefix := path.Dir(f.relativePath())
	for _, subExt := range []string{".vtt", ".srt", ".ass"} {
		candKey := path.Join(dirPrefix, stem+subExt)
		if subFile, ok := c.Get(candKey); ok && !subFile.IsDir {
			return subFile, true
		}
	}
	return nil, false
}

func (f File) ListFile() ListFile {
	lf := ListFile{
		Name:        f.Name,
		ModDate:     f.ModDate,
		SizeBytes:   strconv.FormatInt(f.Size, 10),
		IsDir:       f.IsDir,
		ContentType: f.ContentType,
		DetailURL:   f.urlFor("detail"),
		ContentURL:  f.urlFor("content"),
		VideoURL:    f.urlFor("video"),
		ViewURL:     f.urlFor("view"),
		Directories: removeEmpty(strings.Split(filepath.ToSlash(f.RelPath), "/")),
		Meta:        f.Meta,
	}
	if !f.IsDir {
		lf.VlcURL = f.urlFor("vlc")
		if sub, ok := findPairedSubtitle(Cache, f); ok {
			lf.SubtitleURL = sub.urlFor("vtt")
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
