package main

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Snapshot is one immutable result of a sync cycle plus the indexes every
// view needs. It is built once by the sync goroutine and never mutated, so
// handlers read it without locks and every lookup is a map access instead of
// a full scan of Items.
type Snapshot struct {
	Items    CacheMap
	Cycle    int64
	UpdateID uint32

	children  map[string][]*File // parent dir key ("/" or "/a/b") -> direct children, dirs first then by name
	subtitles map[string]*File   // media key -> paired .vtt/.srt/.ass

	musicOnce sync.Once
	music     *musicIndex // built lazily on first Subsonic request
}

func buildSnapshot(items CacheMap, cycle int64, updateID uint32) *Snapshot {
	s := &Snapshot{
		Items:     items,
		Cycle:     cycle,
		UpdateID:  updateID,
		children:  make(map[string][]*File),
		subtitles: make(map[string]*File),
	}
	for key, f := range items {
		parent := path.Dir(key)
		s.children[parent] = append(s.children[parent], f)
	}
	for _, kids := range s.children {
		sortDirsFirstByName(kids)
	}
	for key, f := range items {
		if sub := pairSubtitle(items, key, f); sub != nil {
			s.subtitles[key] = sub
		}
	}
	return s
}

func sortDirsFirstByName(files []*File) {
	sort.Slice(files, func(i, j int) bool {
		if files[i].IsDir != files[j].IsDir {
			return files[i].IsDir
		}
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})
}

func pairSubtitle(items CacheMap, key string, f *File) *File {
	if f.IsDir {
		return nil
	}
	ext := filepath.Ext(f.Name)
	switch strings.ToLower(ext) {
	case "", ".srt", ".vtt", ".ass":
		return nil
	}
	stem := strings.TrimSuffix(f.Name, ext)
	dir := path.Dir(key)
	for _, subExt := range []string{".vtt", ".srt", ".ass"} {
		if sub, ok := items[path.Join(dir, stem+subExt)]; ok && !sub.IsDir {
			return sub
		}
	}
	return nil
}

func (s *Snapshot) Get(k string) (*File, bool) {
	f, ok := s.Items[k]
	return f, ok
}

func (s *Snapshot) SystemUpdateID() uint32 {
	if s.UpdateID == 0 {
		return 1
	}
	return s.UpdateID
}

// Children returns the direct children of directory key dir ("/" for root).
// The returned slice is shared and must not be modified.
func (s *Snapshot) Children(dir string) []*File {
	return s.children[normalizeDirKey(dir)]
}

// Subtitle returns the subtitle paired with f, if any.
func (s *Snapshot) Subtitle(f *File) (*File, bool) {
	sub, ok := s.subtitles[f.relativePath()]
	return sub, ok
}

// ListFiles projects every item matching keep (nil keeps all).
func (s *Snapshot) ListFiles(keep func(*File) bool) []ListFile {
	out := []ListFile{}
	for _, f := range s.Items {
		if keep == nil || keep(f) {
			out = append(out, f.listFile(s))
		}
	}
	return out
}

func normalizeDirKey(dir string) string {
	return path.Join("/", toSlashPath(dir))
}
