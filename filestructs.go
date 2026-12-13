package main

import (
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// CacheMap maps a relative key ("/dir/name") to its File.
type CacheMap map[string]*File
type ListFiles []ListFile

// CacheFiles publishes immutable Snapshots. Only the sync goroutine calls
// Update; request handlers Load a snapshot once and read it without locking.
// Items is only read once to seed snap when constructed via &CacheFiles{Items: ...}.
type CacheFiles struct {
	Items CacheMap
	snap  atomic.Pointer[Snapshot]
}

func newCacheFiles() *CacheFiles {
	c := &CacheFiles{}
	c.snap.Store(buildSnapshot(CacheMap{}, 0, 0))
	return c
}

// Load returns the current snapshot; it is never nil.
func (c *CacheFiles) Load() *Snapshot {
	if s := c.snap.Load(); s != nil {
		return s
	}
	seed := make(CacheMap, len(c.Items))
	for k, v := range c.Items {
		seed[k] = v
	}
	initSnap := buildSnapshot(seed, 0, 0)
	if c.snap.CompareAndSwap(nil, initSnap) {
		return initSnap
	}
	return c.snap.Load()
}

func (c *CacheFiles) Update(newItems CacheMap) {
	prev := c.Load()
	id := prev.UpdateID + 1
	if id == 0 {
		id = 1
	}
	c.snap.Store(buildSnapshot(newItems, time.Now().UnixNano(), id))
}

// Set publishes a copy of the current snapshot with k replaced.
func (c *CacheFiles) Set(k string, f *File) {
	prev := c.Load()
	items := make(CacheMap, len(prev.Items)+1)
	for key, v := range prev.Items {
		items[key] = v
	}
	items[k] = f
	c.snap.Store(buildSnapshot(items, prev.Cycle, prev.UpdateID))
}

func (c *CacheFiles) Get(k string) (*File, bool) { return c.Load().Get(k) }
func (c *CacheFiles) Length() int                { return len(c.Load().Items) }
func (c *CacheFiles) LastCycle() int64           { return c.Load().Cycle }
func (c *CacheFiles) LastCycleSec() int          { return int(c.LastCycle() / 1e9) }
func (c *CacheFiles) SystemUpdateID() uint32     { return c.Load().SystemUpdateID() }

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

// ListFile projects f for API responses against the active Snapshot.
func (f File) ListFile() ListFile {
	return f.listFile(Cache.Load())
}

// listFile projects f for API responses, using snap to attach a paired subtitle.
func (f File) listFile(snap *Snapshot) ListFile {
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
		if sub, ok := snap.Subtitle(&f); ok {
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
