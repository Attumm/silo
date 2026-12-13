package main

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"strings"
	"time"
)

func syncFiles(ctx context.Context) {
	interval := time.Duration(SETTINGS.GetInt("sync")) * time.Second
	if interval <= 0 {
		interval = 600 * time.Second
	}

	syncOnce(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncOnce(ctx)
		}
	}
}

func syncOnce(ctx context.Context) {
	start := time.Now()
	if ActiveStorage == nil {
		ActiveStorage = initStorage()
	}
	if SETTINGS.Get("probe") == "true" && strings.EqualFold(SETTINGS.Get("backend"), "local") {
		if n, err := enrichLocalArchive(ctx, SETTINGS.Get("base")); err == nil && n > 0 {
			fmt.Printf("enriched %d media sidecar(s)\n", n)
		}
	}

	fileChan, err := ActiveStorage.Walk(ctx)
	if err != nil {
		log.Printf("sync: walk error: %v", err)
		return
	}

	prevSnap := Cache.Load()
	items := make(map[string]*File)
	updateCache := false

	for file := range fileChan {
		filePath := file.relativePath()
		cachedFile, found := prevSnap.Get(filePath)
		if !found || cachedFile.ModDate != file.ModDate || cachedFile.Size != file.Size || cachedFile.ETag != file.ETag || !reflect.DeepEqual(cachedFile.Meta, file.Meta) || !coverFileEqual(cachedFile.CoverFile, file.CoverFile) {
			updateCache = true
			if !file.IsDir && file.ContentType == "" {
				file.SetContentType()
			}
			items[filePath] = file
		} else {
			items[filePath] = cachedFile
		}
	}
	if checker, ok := ActiveStorage.(WalkErrorChecker); ok {
		if walkErr := checker.LastWalkError(); walkErr != nil {
			log.Printf("sync: preserving existing Cache (%d items) due to upstream walk error: %v", len(prevSnap.Items), walkErr)
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	if updateCache || len(items) != len(prevSnap.Items) {
		fmt.Println("update items", updateCache, len(items), len(prevSnap.Items))
		Cache.Update(items)
	}
	fmt.Println("ingestion took:", time.Since(start))
}

func coverFileEqual(a, b *File) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Name == b.Name && a.Size == b.Size && a.ModDate == b.ModDate && a.ETag == b.ETag && a.StorageKey == b.StorageKey
}
