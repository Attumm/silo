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

	items := make(map[string]*File)
	updateCache := false

	for file := range fileChan {
		filePath := file.relativePath()
		cachedFile, found := Cache.Get(filePath)
		if !found || cachedFile.ModDate != file.ModDate || cachedFile.Size != file.Size || cachedFile.ETag != file.ETag || !reflect.DeepEqual(cachedFile.Meta, file.Meta) {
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
			log.Printf("sync: preserving existing Cache (%d items) due to upstream walk error: %v", Cache.Length(), walkErr)
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	if updateCache || len(items) != Cache.Length() {
		fmt.Println("update items", updateCache, len(items), Cache.Length())
		Cache.Update(items)
	}
	fmt.Println("ingestion took:", time.Since(start))
}
