package storage

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/pathutil"
)

type LocalStorage struct {
	Base string
	Cfg  *config.Settings
}

func (ls *LocalStorage) basePath() string {
	if ls.Base != "" {
		return ls.Base
	}
	if ls.Cfg != nil {
		return ls.Cfg.Get("base")
	}
	return ""
}

func (ls *LocalStorage) Walk(ctx context.Context) (<-chan *catalog.File, error) {
	ch := make(chan *catalog.File, 100)
	base := ls.basePath()
	absBase, err := filepath.Abs(base)
	if err != nil {
		close(ch)
		return ch, err
	}
	go func() {
		defer close(ch)
		ls.walkDir(ctx, absBase, absBase, ch)
	}()
	return ch, nil
}

func (ls *LocalStorage) walkDir(ctx context.Context, absBase, current string, ch chan<- *catalog.File) {
	select {
	case <-ctx.Done():
		return
	default:
	}

	entries, err := os.ReadDir(current)
	if err != nil {
		log.Printf("sync: unable to read dir %q: %v", current, err)
		return
	}

	relDirOS, err := filepath.Rel(absBase, current)
	if err != nil || relDirOS == "." {
		relDirOS = ""
	}
	relSlash := "/"
	if relDirOS != "" {
		relSlash = "/" + strings.Trim(filepath.ToSlash(relDirOS), "/") + "/"
	}

	coverEntries := make(map[string]fs.DirEntry)
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), catalog.CoverSidecarSuffix) {
			coverEntries[strings.TrimSuffix(entry.Name(), catalog.CoverSidecarSuffix)] = entry
		}
	}

	for _, entry := range entries {
		if catalog.IsSidecarName(entry.Name()) || strings.HasPrefix(entry.Name(), uploadTempPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		f := &catalog.File{
			Name:    entry.Name(),
			ModDate: info.ModTime().Unix(),
			Size:    info.Size(),
			AbsPath: current,
			RelPath: relSlash,
			IsDir:   entry.IsDir(),
		}
		if !entry.IsDir() {
			metaPath := filepath.Join(current, entry.Name()+catalog.ShadowSuffix)
			if raw, err := os.ReadFile(metaPath); err == nil {
				var m catalog.ShadowMeta
				if json.Unmarshal(raw, &m) == nil {
					f.Meta = &m
				}
			}
			if ce, ok := coverEntries[entry.Name()]; ok {
				if cInfo, err := ce.Info(); err == nil && !cInfo.IsDir() {
					f.CoverFile = &catalog.File{
						Name:        ce.Name(),
						Size:        cInfo.Size(),
						AbsPath:     current,
						RelPath:     relSlash,
						ContentType: "image/jpeg",
						ModDate:     cInfo.ModTime().Unix(),
					}
				}
			}
		}
		ch <- f
		if entry.IsDir() {
			ls.walkDir(ctx, absBase, filepath.Join(current, entry.Name()), ch)
		}
	}
}

func (ls *LocalStorage) Open(_ context.Context, f *catalog.File) (io.ReadSeekCloser, error) {
	return os.Open(f.FullPath())
}

func (ls *LocalStorage) Put(_ context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return ls.store(dirs, filename, r, true)
}

func (ls *LocalStorage) Create(_ context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return ls.store(dirs, filename, r, false)
}

// store writes r to a temp file next to the target and only then moves it
// into place, so a failed upload never truncates an existing file.
func (ls *LocalStorage) store(dirs []string, filename string, r io.Reader, overwrite bool) (string, []string, error) {
	base := ls.basePath()
	fp, err := pathutil.SafeJoinBase(base, dirs, filename)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		return "", nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(fp), uploadTempPrefix+"*")
	if err != nil {
		return "", nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		return "", nil, err
	}
	_ = os.Chmod(tmpName, 0o644)
	if overwrite {
		err = os.Rename(tmpName, fp)
	} else {
		err = os.Link(tmpName, fp)
	}
	if err != nil {
		return "", nil, err
	}
	absBase, _ := filepath.Abs(base)
	relOS, _ := filepath.Rel(absBase, fp)
	relSlash := "/" + strings.TrimLeft(filepath.ToSlash(relOS), "/")
	dirParts := pathutil.RemoveEmpty(strings.Split(path.Dir(relSlash), "/"))
	return relSlash, dirParts, nil
}

func (ls *LocalStorage) Delete(_ context.Context, f *catalog.File) error {
	_ = os.Remove(f.FullPath() + catalog.ShadowSuffix)
	_ = os.Remove(f.FullPath() + catalog.CoverSidecarSuffix)
	return os.Remove(f.FullPath())
}
