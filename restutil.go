package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Response structs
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

func filter(c *CacheFiles, filters []string) []ListFile {
	newItems := []ListFile{}
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	for _, file := range c.Items {
		if notContains(file.Name, filters) {
			newItems = append(newItems, file.ListFile())
		}
	}
	return newItems
}

func notContains(item string, searchTerms []string) bool {
	for _, searchTerm := range searchTerms {
		if !strings.Contains(item, searchTerm) {
			return false
		}
	}
	return true
}

func contains(item string, searchTerms []string) bool {
	for _, searchTerm := range searchTerms {
		if strings.Contains(item, searchTerm) {
			return true
		}
	}
	return false
}

func exclude(items []ListFile, filters []string) []ListFile {
	newItems := []ListFile{}
	for _, file := range items {
		if !contains(file.Name, filters) {
			newItems = append(newItems, file)
		}
	}
	return newItems
}

func list(c *CacheFiles) []ListFile {
	newItems := []ListFile{}
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	for _, file := range c.Items {
		newItems = append(newItems, file.ListFile())
	}
	return newItems
}

func listTypeAhead(c *CacheFiles, prefix string) []ListFile {
	newItems := []ListFile{}
	c.Mu.RLock()
	defer c.Mu.RUnlock()
	for _, file := range c.Items {
		if strings.HasPrefix(file.Name, prefix) {
			newItems = append(newItems, file.ListFile())
		}
	}
	return newItems
}

func subDir(full, sub []string) bool {
	if len(full) < len(sub) {
		return false
	}
	for i, v := range sub {
		if v != full[i] {
			return false
		}
	}
	return true
}

func filterDirs(items []ListFile, filters []string) []ListFile {
	newItems := []ListFile{}
	for _, item := range items {
		if subDir(item.Directories, filters) {
			newItems = append(newItems, item)
		}
	}
	return newItems
}

func sortBy(items []ListFile, attr string) {
	sizeOf := func(s string) int64 {
		n, _ := strconv.ParseInt(s, 10, 64)
		return n
	}
	sortFuncs := map[string]func(int, int) bool{
		"name":  func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) },
		"-name": func(i, j int) bool { return strings.ToLower(items[i].Name) > strings.ToLower(items[j].Name) },
		"-date": func(i, j int) bool { return items[i].ModDate < items[j].ModDate },
		"date":  func(i, j int) bool { return items[i].ModDate > items[j].ModDate },
		"size":  func(i, j int) bool { return sizeOf(items[i].SizeBytes) < sizeOf(items[j].SizeBytes) },
		"-size": func(i, j int) bool { return sizeOf(items[i].SizeBytes) > sizeOf(items[j].SizeBytes) },
	}
	if sortFunc, found := sortFuncs[attr]; found {
		sort.Slice(items, sortFunc)
	}
}

func filterByType(items []ListFile, mediaType string) []ListFile {
	if mediaType == "" || mediaType == "all" {
		return items
	}
	out := []ListFile{}
	for _, item := range items {
		if item.IsDir {
			continue
		}
		ct := strings.ToLower(item.ContentType)
		switch mediaType {
		case "image":
			if strings.HasPrefix(ct, "image/") {
				out = append(out, item)
			}
		case "video":
			if strings.HasPrefix(ct, "video/") {
				out = append(out, item)
			}
		case "audio":
			if strings.HasPrefix(ct, "audio/") {
				out = append(out, item)
			}
		case "document":
			if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "pdf") || strings.Contains(ct, "json") || strings.Contains(ct, "xml") {
				out = append(out, item)
			}
		default:
			if strings.Contains(ct, strings.ToLower(mediaType)) {
				out = append(out, item)
			}
		}
	}
	return out
}

func setHeader(w http.ResponseWriter) {
	cors := SETTINGS.Get("cors")
	if cors != "" && cors != "not-set" {
		w.Header().Set("Access-Control-Allow-Origin", cors)
	}
	w.Header().Set("Last-Update", strconv.Itoa(Cache.LastCycleSec()))
}
