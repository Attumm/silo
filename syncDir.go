package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

func syncFiles(ctx context.Context, path string) {
	interval := time.Duration(SETTINGS.GetInt("sync")) * time.Second
	if interval <= 0 {
		interval = 600 * time.Second
	}

	syncOnce(path)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncOnce(path)
		}
	}
}

func syncOnce(path string) {
	start := time.Now()
	fileChan := make(chan *File, 100)
	go DirWalk(path, fileChan, true)
	items := make(map[string]*File)

	updateCache := false
	for file := range fileChan {
		filePath := file.relativePath()
		cachedFile, found := Cache.Get(filePath)
		if !found || cachedFile.ModDate != file.ModDate {
			updateCache = true
			if !file.IsDir {
				file.SetContentType()
			}
			items[filePath] = file
		} else {
			items[filePath] = cachedFile
		}
	}
	if updateCache || len(items) != Cache.Length() {
		fmt.Println("update items", updateCache, len(items), Cache.Length())
		Cache.Update(items)
	}
	fmt.Println("ingestion took:", time.Since(start))
}

func DirWalk(path string, fileChan chan *File, toplevel bool) {
	if toplevel {
		defer close(fileChan)
	}

	var absPath string
	if filepath.IsAbs(path) {
		absPath = path
	} else {
		var err error
		absPath, err = filepath.Abs(path)
		if err != nil {
			log.Printf("sync: unable to resolve path %q: %v", path, err)
			return
		}
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		log.Printf("sync: unable to read dir %q: %v", absPath, err)
		return
	}
	basePath := SETTINGS.Get("base")

	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			log.Printf("sync: unable to stat %q: %v", entry.Name(), err)
			continue
		}
		relDir := ""
		if len(path) >= len(basePath) {
			relDir = path[len(basePath):]
		}
		fileChan <- &File{
			Name:    entry.Name(),
			ModDate: info.ModTime().Unix(),
			Size:    info.Size(),
			AbsPath: absPath,
			RelPath: relDir + string(filepath.Separator),
			IsDir:   entry.IsDir(),
		}
		if entry.IsDir() {
			DirWalk(filepath.Join(path, entry.Name()), fileChan, false)
		}
	}
}
