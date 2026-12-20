package catalog

import (
	"sort"
	"strconv"
	"strings"
)

func Filter(snap *Snapshot, filters []string) []ListFile {
	return snap.ListFiles(func(f *File) bool { return NotContains(f.Name, filters) })
}

func NotContains(item string, searchTerms []string) bool {
	for _, searchTerm := range searchTerms {
		if !strings.Contains(item, searchTerm) {
			return false
		}
	}
	return true
}

func Contains(item string, searchTerms []string) bool {
	for _, searchTerm := range searchTerms {
		if strings.Contains(item, searchTerm) {
			return true
		}
	}
	return false
}

func Exclude(items []ListFile, filters []string) []ListFile {
	newItems := []ListFile{}
	for _, file := range items {
		if !Contains(file.Name, filters) {
			newItems = append(newItems, file)
		}
	}
	return newItems
}

func List(snap *Snapshot) []ListFile {
	return snap.ListFiles(nil)
}

func ListTypeAhead(snap *Snapshot, prefix string) []ListFile {
	return snap.ListFiles(func(f *File) bool { return strings.HasPrefix(f.Name, prefix) })
}

func SubDir(full, sub []string) bool {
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

func FilterDirs(items []ListFile, filters []string) []ListFile {
	newItems := []ListFile{}
	for _, item := range items {
		if SubDir(item.Directories, filters) {
			newItems = append(newItems, item)
		}
	}
	return newItems
}

func SortBy(items []ListFile, attr string) {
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

func FilterByType(items []ListFile, mediaType string) []ListFile {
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
