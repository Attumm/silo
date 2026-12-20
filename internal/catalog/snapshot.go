package catalog

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Attumm/silo/internal/pathutil"
)

// Reader provides strictly read-only access to the immutable Snapshot catalog.
// Protocol handlers receive Reader instead of *CacheFiles so mutating the catalog
// from an HTTP handler is impossible at compile time.
type Reader interface {
	Load() *Snapshot
	Get(k string) (*File, bool)
	Length() int
	LastCycle() int64
	LastCycleSec() int
	SystemUpdateID() uint32
}

// CacheFiles publishes immutable Snapshots. Only the background sync goroutine
// calls Update; request handlers Load a snapshot once and read it without locking.
type CacheFiles struct {
	Items CacheMap
	snap  atomic.Pointer[Snapshot]
}

func NewCacheFiles() *CacheFiles {
	c := &CacheFiles{}
	c.snap.Store(BuildSnapshot(CacheMap{}, 0, 0))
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
	initSnap := BuildSnapshot(seed, 0, 0)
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
	c.snap.Store(BuildSnapshot(newItems, time.Now().UnixNano(), id))
}

// Set publishes a copy of the current snapshot with k replaced (used only in tests).
func (c *CacheFiles) Set(k string, f *File) {
	prev := c.Load()
	items := make(CacheMap, len(prev.Items)+1)
	for key, v := range prev.Items {
		items[key] = v
	}
	items[k] = f
	c.snap.Store(BuildSnapshot(items, prev.Cycle, prev.UpdateID))
}

func (c *CacheFiles) Get(k string) (*File, bool) { return c.Load().Get(k) }
func (c *CacheFiles) Length() int                { return len(c.Load().Items) }
func (c *CacheFiles) LastCycle() int64           { return c.Load().Cycle }
func (c *CacheFiles) LastCycleSec() int          { return int(c.LastCycle() / 1e9) }
func (c *CacheFiles) SystemUpdateID() uint32     { return c.Load().SystemUpdateID() }

// Snapshot is one immutable result of a sync cycle plus the indexes every
// view needs. It is built once by the sync goroutine and never mutated, so
// handlers read it without locks and every lookup is a map access.
type Snapshot struct {
	Items    CacheMap
	Cycle    int64
	UpdateID uint32

	children  map[string][]*File // parent dir key ("/" or "/a/b") -> direct children, dirs first then by name
	subtitles map[string]*File   // media key -> paired .vtt/.srt/.ass

	musicOnce sync.Once
	musicIdx  any // built lazily on first Subsonic request via MemoizeMusic
}

func BuildSnapshot(items CacheMap, cycle int64, updateID uint32) *Snapshot {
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
	return s.children[NormalizeDirKey(dir)]
}

// Subtitle returns the subtitle paired with f, if any.
func (s *Snapshot) Subtitle(f *File) (*File, bool) {
	sub, ok := s.subtitles[f.RelativePath()]
	return sub, ok
}

// ListFiles projects every item matching keep (nil keeps all).
func (s *Snapshot) ListFiles(keep func(*File) bool) []ListFile {
	out := []ListFile{}
	for _, f := range s.Items {
		if keep == nil || keep(f) {
			out = append(out, f.ListFile(s))
		}
	}
	return out
}

// MemoizeMusic computes and memoizes an opaque derived index (e.g. Subsonic's
// *musicIndex) once per immutable Snapshot without creating a package cycle.
func (s *Snapshot) MemoizeMusic(build func(*Snapshot) any) any {
	s.musicOnce.Do(func() {
		s.musicIdx = build(s)
	})
	return s.musicIdx
}

func NormalizeDirKey(dir string) string {
	return path.Join("/", pathutil.ToSlashPath(dir))
}
