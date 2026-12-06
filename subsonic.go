package main

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math/rand"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const subsonicAPIVersion = "1.16.1"

func subsonicEncodeID(relPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(relPath))
}

func subsonicDecodeID(id string) (string, bool) {
	if id == "" || id == "1" || id == "root" {
		return "/", true
	}
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", false
	}
	s := string(raw)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return s, true
}

func isAudioFile(f *File) bool {
	if f == nil || f.IsDir {
		return false
	}
	return strings.HasPrefix(strings.ToLower(f.ContentType), "audio/")
}

func subsonicCheckAuth(r *http.Request) bool {
	apiKey := SETTINGS.Get("apikey")
	if apiKey == "" || apiKey == "not-set" {
		return true
	}
	if got := r.Header.Get("X-API-Key"); got == apiKey {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.TrimPrefix(auth, "Bearer ") == apiKey {
		return true
	}
	_ = r.ParseForm()
	if p := r.FormValue("p"); p != "" {
		if strings.HasPrefix(p, "enc:") {
			if dec, err := hex.DecodeString(strings.TrimPrefix(p, "enc:")); err == nil {
				p = string(dec)
			}
		}
		if p == apiKey {
			return true
		}
	}
	if tok, salt := r.FormValue("t"), r.FormValue("s"); tok != "" && salt != "" {
		sum := md5.Sum([]byte(apiKey + salt))
		if strings.EqualFold(tok, hex.EncodeToString(sum[:])) {
			return true
		}
	}
	return false
}

// ============================================================================
// Subsonic XML / JSON Wire Structs
// ============================================================================

type subsonicEnvelope struct {
	XMLName        xml.Name    `xml:"http://subsonic.org/restapi subsonic-response" json:"-"`
	Status         string      `xml:"status,attr" json:"status"`
	Version        string      `xml:"version,attr" json:"version"`
	Type           string      `xml:"type,attr" json:"type"`
	ServerVersion  string      `xml:"serverVersion,attr" json:"serverVersion"`
	OpenSubsonic   bool        `xml:"openSubsonic,attr" json:"openSubsonic"`
	Error          *subError   `xml:"error,omitempty" json:"error,omitempty"`
	License        *subLicense `xml:"license,omitempty" json:"license,omitempty"`
	Extensions     *subExts    `xml:"openSubsonicExtensions,omitempty" json:"openSubsonicExtensions,omitempty"`
	MusicFolders   *subFolders `xml:"musicFolders,omitempty" json:"musicFolders,omitempty"`
	Indexes        *subIndexes `xml:"indexes,omitempty" json:"indexes,omitempty"`
	Artists        *subArtists `xml:"artists,omitempty" json:"artists,omitempty"`
	Artist         *subArtist     `xml:"artist,omitempty" json:"artist,omitempty"`
	Directory      *subDirectory  `xml:"directory,omitempty" json:"directory,omitempty"`
	Album          *subAlbum   `xml:"album,omitempty" json:"album,omitempty"`
	AlbumList      *subAlbums  `xml:"albumList,omitempty" json:"albumList,omitempty"`
	AlbumList2     *subAlbums  `xml:"albumList2,omitempty" json:"albumList2,omitempty"`
	RandomSongs    *subSongs   `xml:"randomSongs,omitempty" json:"randomSongs,omitempty"`
	SongsByGenre   *subSongs   `xml:"songsByGenre,omitempty" json:"songsByGenre,omitempty"`
	Genres         *subGenres  `xml:"genres,omitempty" json:"genres,omitempty"`
	SearchResult2  *subSearch  `xml:"searchResult2,omitempty" json:"searchResult2,omitempty"`
	SearchResult3  *subSearch  `xml:"searchResult3,omitempty" json:"searchResult3,omitempty"`
	Song           *subChild   `xml:"song,omitempty" json:"song,omitempty"`
	Starred        *subSearch  `xml:"starred,omitempty" json:"starred,omitempty"`
	Starred2       *subSearch  `xml:"starred2,omitempty" json:"starred2,omitempty"`
	Playlists      *subPLists  `xml:"playlists,omitempty" json:"playlists,omitempty"`
	User           *subUser    `xml:"user,omitempty" json:"user,omitempty"`
}

type subError struct {
	Code    int    `xml:"code,attr" json:"code"`
	Message string `xml:"message,attr" json:"message"`
}

type subLicense struct {
	Valid bool `xml:"valid,attr" json:"valid"`
}

type subExts struct {
	Items []subExt `xml:"openSubsonicExtension" json:"openSubsonicExtension"`
}

type subExt struct {
	Name     string `xml:"name,attr" json:"name"`
	Versions []int  `xml:"versions" json:"versions"`
}

type subFolders struct {
	Folders []subFolder `xml:"musicFolder" json:"musicFolder"`
}

type subFolder struct {
	ID   string `xml:"id,attr" json:"id"`
	Name string `xml:"name,attr" json:"name"`
}

type subIndexes struct {
	LastModified int64      `xml:"lastModified,attr" json:"lastModified"`
	Indexes      []subIndex `xml:"index" json:"index"`
	Children     []subChild `xml:"child,omitempty" json:"child,omitempty"`
}

type subArtists struct {
	Indexes []subIndex `xml:"index" json:"index"`
}

type subIndex struct {
	Name    string      `xml:"name,attr" json:"name"`
	Artists []subArtist `xml:"artist" json:"artist"`
}

type subArtist struct {
	ID         string     `xml:"id,attr" json:"id"`
	Name       string     `xml:"name,attr" json:"name"`
	AlbumCount int        `xml:"albumCount,attr" json:"albumCount"`
	CoverArt   string     `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Albums     []subAlbum `xml:"album,omitempty" json:"album,omitempty"`
}

type subDirectory struct {
	ID       string     `xml:"id,attr" json:"id"`
	Parent   string     `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Name     string     `xml:"name,attr" json:"name"`
	Children []subChild `xml:"child" json:"child"`
}

type subAlbums struct {
	Albums []subAlbum `xml:"album" json:"album"`
}

type subAlbum struct {
	ID        string     `xml:"id,attr" json:"id"`
	Parent    string     `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Name      string     `xml:"name,attr" json:"name"`
	Title     string     `xml:"title,attr" json:"title"`
	Artist    string     `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	ArtistID  string     `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	IsDir     bool       `xml:"isDir,attr" json:"isDir"`
	CoverArt  string     `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	SongCount int        `xml:"songCount,attr" json:"songCount"`
	Created   string     `xml:"created,attr" json:"created"`
	Songs     []subChild `xml:"song,omitempty" json:"song,omitempty"`
}

type subSongs struct {
	Songs []subChild `xml:"song" json:"song"`
}

type subGenres struct {
	Genres []subGenre `xml:"genre" json:"genre"`
}

type subGenre struct {
	SongCount  int    `xml:"songCount,attr" json:"songCount"`
	AlbumCount int    `xml:"albumCount,attr" json:"albumCount"`
	Value      string `xml:",chardata" json:"value"`
}

type subSearch struct {
	Artists []subArtist `xml:"artist,omitempty" json:"artist,omitempty"`
	Albums  []subAlbum  `xml:"album,omitempty" json:"album,omitempty"`
	Songs   []subChild  `xml:"song,omitempty" json:"song,omitempty"`
}

type subPLists struct {
	Playlists []any `xml:"playlist,omitempty" json:"playlist,omitempty"`
}

type subUser struct {
	Username            string `xml:"username,attr" json:"username"`
	ScrobblingEnabled   bool   `xml:"scrobblingEnabled,attr" json:"scrobblingEnabled"`
	DownloadRole        bool   `xml:"downloadRole,attr" json:"downloadRole"`
	StreamRole          bool   `xml:"streamRole,attr" json:"streamRole"`
	UploadRole          bool   `xml:"uploadRole,attr" json:"uploadRole"`
	PlaylistRole        bool   `xml:"playlistRole,attr" json:"playlistRole"`
	PodcastRole         bool   `xml:"podcastRole,attr" json:"podcastRole"`
}

type subChild struct {
	ID          string `xml:"id,attr" json:"id"`
	Parent      string `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	IsDir       bool   `xml:"isDir,attr" json:"isDir"`
	Title       string `xml:"title,attr" json:"title"`
	Album       string `xml:"album,attr,omitempty" json:"album,omitempty"`
	AlbumID     string `xml:"albumId,attr,omitempty" json:"albumId,omitempty"`
	Artist      string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	ArtistID    string `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	CoverArt    string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Size        int64  `xml:"size,attr,omitempty" json:"size,omitempty"`
	ContentType string `xml:"contentType,attr,omitempty" json:"contentType,omitempty"`
	Suffix      string `xml:"suffix,attr,omitempty" json:"suffix,omitempty"`
	Path        string `xml:"path,attr,omitempty" json:"path,omitempty"`
	Type        string `xml:"type,attr,omitempty" json:"type,omitempty"`
	Created     string `xml:"created,attr,omitempty" json:"created,omitempty"`
}

func writeSubsonic(w http.ResponseWriter, r *http.Request, env subsonicEnvelope) {
	if env.Status == "" {
		env.Status = "ok"
	}
	env.Version = subsonicAPIVersion
	env.Type = "silo"
	env.ServerVersion = "1.0.0"
	env.OpenSubsonic = true

	format := strings.ToLower(r.FormValue("f"))
	if format == "json" || format == "jsonp" {
		// In OpenSubsonic JSON, OpenSubsonicExtensions array serializes directly
		payload := map[string]any{
			"subsonic-response": env,
		}
		if env.Extensions != nil {
			// Flatten openSubsonicExtensions wrapper in JSON per OpenSubsonic spec
			raw, _ := json.Marshal(env)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			m["openSubsonicExtensions"] = env.Extensions.Items
			payload["subsonic-response"] = m
		}
		out, _ := json.Marshal(payload)
		if format == "jsonp" {
			cb := r.FormValue("callback")
			if cb == "" {
				cb = "callback"
			}
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, "%s(%s);", cb, string(out))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write(out)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(env)
}

func writeSubsonicErr(w http.ResponseWriter, r *http.Request, code int, msg string) {
	writeSubsonic(w, r, subsonicEnvelope{
		Status: "failed",
		Error:  &subError{Code: code, Message: msg},
	})
}

// ============================================================================
// Subsonic / OpenSubsonic Router (/rest/*)
// ============================================================================

func subsonicHandler(w http.ResponseWriter, r *http.Request) {
	if SETTINGS.Get("subsonic") != "true" {
		http.NotFound(w, r)
		return
	}
	setHeader(w)
	_ = r.ParseForm()

	if !subsonicCheckAuth(r) {
		writeSubsonicErr(w, r, 40, "Wrong username or password")
		return
	}

	action := strings.TrimPrefix(r.URL.Path, "/rest/")
	action = strings.TrimSuffix(action, ".view")
	action = strings.Trim(action, "/")

	switch action {
	case "ping":
		writeSubsonic(w, r, subsonicEnvelope{})
	case "getLicense":
		writeSubsonic(w, r, subsonicEnvelope{License: &subLicense{Valid: true}})
	case "getOpenSubsonicExtensions":
		writeSubsonic(w, r, subsonicEnvelope{
			Extensions: &subExts{
				Items: []subExt{{Name: "formPost", Versions: []int{1}}},
			},
		})
	case "getMusicFolders":
		writeSubsonic(w, r, subsonicEnvelope{
			MusicFolders: &subFolders{
				Folders: []subFolder{{ID: "1", Name: "Silo Library"}},
			},
		})
	case "getIndexes":
		idx, rootTracks := buildSubsonicIndexes()
		writeSubsonic(w, r, subsonicEnvelope{
			Indexes: &subIndexes{
				LastModified: int64(Cache.LastCycleSec()),
				Indexes:      idx,
				Children:     rootTracks,
			},
		})
	case "getArtists":
		idx, _ := buildSubsonicIndexes()
		writeSubsonic(w, r, subsonicEnvelope{Artists: &subArtists{Indexes: idx}})
	case "getArtist":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Artist not found")
			return
		}
		art, ok := buildSubsonicArtist(rel)
		if !ok {
			writeSubsonicErr(w, r, 70, "Artist not found")
			return
		}
		writeSubsonic(w, r, subsonicEnvelope{Artist: &art})
	case "getMusicDirectory":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Directory not found")
			return
		}
		dir, ok := buildSubsonicDirectory(rel)
		if !ok {
			writeSubsonicErr(w, r, 70, "Directory not found")
			return
		}
		writeSubsonic(w, r, subsonicEnvelope{Directory: &dir})
	case "getAlbum":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Album not found")
			return
		}
		alb, ok := buildSubsonicAlbum(rel, true)
		if !ok {
			writeSubsonicErr(w, r, 70, "Album not found")
			return
		}
		writeSubsonic(w, r, subsonicEnvelope{Album: &alb})
	case "getAlbumList", "getAlbumList2":
		albums := buildSubsonicAlbumList(r)
		if action == "getAlbumList2" {
			writeSubsonic(w, r, subsonicEnvelope{AlbumList2: &subAlbums{Albums: albums}})
		} else {
			writeSubsonic(w, r, subsonicEnvelope{AlbumList: &subAlbums{Albums: albums}})
		}
	case "getRandomSongs":
		size := 20
		if n, err := strconv.Atoi(r.FormValue("size")); err == nil && n > 0 {
			size = n
		}
		songs := collectAllSubsonicSongs("")
		rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
		if len(songs) > size {
			songs = songs[:size]
		}
		writeSubsonic(w, r, subsonicEnvelope{RandomSongs: &subSongs{Songs: songs}})
	case "getGenres":
		songs := collectAllSubsonicSongs("")
		writeSubsonic(w, r, subsonicEnvelope{
			Genres: &subGenres{Genres: []subGenre{{Value: "Library", SongCount: len(songs), AlbumCount: 1}}},
		})
	case "getSongsByGenre":
		songs := collectAllSubsonicSongs("")
		writeSubsonic(w, r, subsonicEnvelope{SongsByGenre: &subSongs{Songs: songs}})
	case "search2", "search3":
		res := runSubsonicSearch(r)
		if action == "search3" {
			writeSubsonic(w, r, subsonicEnvelope{SearchResult3: &res})
		} else {
			writeSubsonic(w, r, subsonicEnvelope{SearchResult2: &res})
		}
	case "getSong":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Song not found")
			return
		}
		f, found := Cache.Get(rel)
		if !found || f.IsDir {
			writeSubsonicErr(w, r, 70, "Song not found")
			return
		}
		ch := fileToSubChild(f)
		writeSubsonic(w, r, subsonicEnvelope{Song: &ch})
	case "stream", "download":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, found := Cache.Get(rel)
		if !found || f.IsDir {
			http.NotFound(w, r)
			return
		}
		serveFileFromStorage(w, r, f)
	case "getCoverArt":
		rel, ok := subsonicDecodeID(r.FormValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		artFile := findCoverArtInCache(rel)
		if artFile == nil {
			http.NotFound(w, r)
			return
		}
		serveFileFromStorage(w, r, artFile)
	case "getStarred", "getStarred2":
		empty := &subSearch{}
		if action == "getStarred2" {
			writeSubsonic(w, r, subsonicEnvelope{Starred2: empty})
		} else {
			writeSubsonic(w, r, subsonicEnvelope{Starred: empty})
		}
	case "getPlaylists":
		writeSubsonic(w, r, subsonicEnvelope{Playlists: &subPLists{}})
	case "getUser":
		u := r.FormValue("username")
		if u == "" {
			u = r.FormValue("u")
		}
		if u == "" {
			u = "silo"
		}
		writeSubsonic(w, r, subsonicEnvelope{
			User: &subUser{
				Username:          u,
				ScrobblingEnabled: false,
				DownloadRole:      true,
				StreamRole:        true,
				UploadRole:        SETTINGS.Get("readonly") != "true",
			},
		})
	case "scrobble", "star", "unstar", "setRating", "savePlayQueue", "getPlayQueue":
		writeSubsonic(w, r, subsonicEnvelope{})
	default:
		writeSubsonicErr(w, r, 0, "Unsupported Subsonic method: "+action)
	}
}

// ============================================================================
// Cache -> Subsonic Projection Helpers
// ============================================================================

func fileToSubChild(f *File) subChild {
	rel := f.relativePath()
	id := subsonicEncodeID(rel)
	parentRel := path.Dir(strings.TrimRight(rel, "/"))
	parentID := "1"
	albumName := "Silo"
	artistName := "Silo"
	artistID := "1"

	dirs := removeEmpty(strings.Split(toSlashPath(f.RelPath), "/"))
	if len(dirs) > 0 {
		artistName = dirs[0]
		artistID = subsonicEncodeID("/" + dirs[0])
		albumName = dirs[len(dirs)-1]
		parentID = subsonicEncodeID(parentRel)
	}

	title := strings.TrimSuffix(f.Name, filepath.Ext(f.Name))
	if f.IsDir {
		title = f.Name
	}
	if f.Meta != nil && f.Meta.Title != "" {
		title = f.Meta.Title
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(f.Name)), ".")
	created := time.Unix(f.ModDate, 0).UTC().Format(time.RFC3339)

	ch := subChild{
		ID:          id,
		Parent:      parentID,
		IsDir:       f.IsDir,
		Title:       title,
		Album:       albumName,
		AlbumID:     parentID,
		Artist:      artistName,
		ArtistID:    artistID,
		Size:        f.Size,
		ContentType: f.ContentType,
		Suffix:      ext,
		Path:        strings.TrimLeft(rel, "/"),
		Type:        "music",
		Created:     created,
	}
	if findCoverArtInCache(parentRel) != nil {
		ch.CoverArt = parentID
	}
	return ch
}

func findCoverArtInCache(rel string) *File {
	if f, ok := Cache.Get(rel); ok && !f.IsDir && strings.HasPrefix(f.ContentType, "image/") {
		return f
	}
	dirRel := rel
	if f, ok := Cache.Get(rel); ok && !f.IsDir {
		dirRel = path.Dir(rel)
	}
	for _, cand := range []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "front.jpg"} {
		if img, ok := Cache.Get(path.Join(dirRel, cand)); ok && !img.IsDir {
			return img
		}
	}
	return nil
}

func buildSubsonicIndexes() ([]subIndex, []subChild) {
	var topDirs []*File
	var rootAudio []subChild

	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		dirs := removeEmpty(strings.Split(toSlashPath(f.RelPath), "/"))
		if len(dirs) == 0 {
			if f.IsDir {
				topDirs = append(topDirs, f)
			} else if isAudioFile(f) {
				rootAudio = append(rootAudio, fileToSubChild(f))
			}
		}
	}
	Cache.Mu.RUnlock()

	byLetter := make(map[string][]subArtist)
	for _, d := range topDirs {
		r := []rune(strings.ToUpper(d.Name))
		letter := "#"
		if len(r) > 0 && unicode.IsLetter(r[0]) {
			letter = string(r[0])
		}
		rel := d.relativePath()
		id := subsonicEncodeID(rel)
		byLetter[letter] = append(byLetter[letter], subArtist{
			ID:         id,
			Name:       d.Name,
			AlbumCount: 1,
			CoverArt:   id,
		})
	}

	letters := make([]string, 0, len(byLetter))
	for k := range byLetter {
		letters = append(letters, k)
	}
	sort.Strings(letters)

	out := make([]subIndex, 0, len(letters))
	for _, k := range letters {
		arts := byLetter[k]
		sort.Slice(arts, func(i, j int) bool { return arts[i].Name < arts[j].Name })
		out = append(out, subIndex{Name: k, Artists: arts})
	}
	sort.Slice(rootAudio, func(i, j int) bool { return rootAudio[i].Title < rootAudio[j].Title })
	return out, rootAudio
}

func buildSubsonicArtist(rel string) (subArtist, bool) {
	if rel == "/" {
		alb, _ := buildSubsonicAlbum("/", false)
		return subArtist{ID: "1", Name: "Silo Library", AlbumCount: 1, Albums: []subAlbum{alb}}, true
	}
	d, ok := Cache.Get(rel)
	if !ok || !d.IsDir {
		return subArtist{}, false
	}
	var albums []subAlbum
	if selfAlb, ok := buildSubsonicAlbum(rel, false); ok && selfAlb.SongCount > 0 {
		albums = append(albums, selfAlb)
	}
	wantDirs := removeEmpty(strings.Split(rel, "/"))
	Cache.Mu.RLock()
	var subDirs []*File
	for _, f := range Cache.Items {
		if !f.IsDir {
			continue
		}
		itemDirs := removeEmpty(strings.Split(toSlashPath(f.RelPath), "/"))
		if len(itemDirs) == len(wantDirs) && equalSlice(itemDirs, wantDirs) {
			subDirs = append(subDirs, f)
		}
	}
	Cache.Mu.RUnlock()
	for _, sd := range subDirs {
		if alb, ok := buildSubsonicAlbum(sd.relativePath(), false); ok {
			albums = append(albums, alb)
		}
	}
	sort.Slice(albums, func(i, j int) bool { return albums[i].Name < albums[j].Name })
	id := subsonicEncodeID(rel)
	return subArtist{
		ID:         id,
		Name:       d.Name,
		AlbumCount: len(albums),
		CoverArt:   id,
		Albums:     albums,
	}, true
}

func buildSubsonicDirectory(rel string) (subDirectory, bool) {
	name := "Silo Library"
	parentID := ""
	id := "1"
	if rel != "/" {
		f, ok := Cache.Get(rel)
		if !ok || !f.IsDir {
			return subDirectory{}, false
		}
		name = f.Name
		id = subsonicEncodeID(rel)
		p := path.Dir(strings.TrimRight(rel, "/"))
		if p == "/" || p == "." {
			parentID = "1"
		} else {
			parentID = subsonicEncodeID(p)
		}
	}

	wantDirs := removeEmpty(strings.Split(rel, "/"))
	var children []subChild
	Cache.Mu.RLock()
	for _, item := range Cache.Items {
		itemDirs := removeEmpty(strings.Split(toSlashPath(item.RelPath), "/"))
		if len(itemDirs) == len(wantDirs) && equalSlice(itemDirs, wantDirs) {
			if item.IsDir || isAudioFile(item) {
				children = append(children, fileToSubChild(item))
			}
		}
	}
	Cache.Mu.RUnlock()

	sort.Slice(children, func(i, j int) bool {
		if children[i].IsDir != children[j].IsDir {
			return children[i].IsDir
		}
		return strings.ToLower(children[i].Title) < strings.ToLower(children[j].Title)
	})
	return subDirectory{ID: id, Parent: parentID, Name: name, Children: children}, true
}

func buildSubsonicAlbum(rel string, includeSongs bool) (subAlbum, bool) {
	name := "Root Tracks"
	id := "1"
	artist := "Silo"
	artistID := "1"
	modUnix := time.Now().Unix()

	if rel != "/" {
		d, ok := Cache.Get(rel)
		if !ok || !d.IsDir {
			return subAlbum{}, false
		}
		name = d.Name
		id = subsonicEncodeID(rel)
		modUnix = d.ModDate
		parts := removeEmpty(strings.Split(rel, "/"))
		if len(parts) > 0 {
			artist = parts[0]
			artistID = subsonicEncodeID("/" + parts[0])
		}
	}

	wantDirs := removeEmpty(strings.Split(rel, "/"))
	var songs []subChild
	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		if !isAudioFile(f) {
			continue
		}
		itemDirs := removeEmpty(strings.Split(toSlashPath(f.RelPath), "/"))
		if len(itemDirs) == len(wantDirs) && equalSlice(itemDirs, wantDirs) {
			songs = append(songs, fileToSubChild(f))
		}
	}
	Cache.Mu.RUnlock()
	sort.Slice(songs, func(i, j int) bool { return songs[i].Title < songs[j].Title })

	alb := subAlbum{
		ID:        id,
		Parent:    artistID,
		Name:      name,
		Title:     name,
		Artist:    artist,
		ArtistID:  artistID,
		IsDir:     true,
		SongCount: len(songs),
		Created:   time.Unix(modUnix, 0).UTC().Format(time.RFC3339),
	}
	if findCoverArtInCache(rel) != nil {
		alb.CoverArt = id
	}
	if includeSongs {
		alb.Songs = songs
	}
	return alb, true
}

func buildSubsonicAlbumList(r *http.Request) []subAlbum {
	dirAudioCount := make(map[string]int)
	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		if isAudioFile(f) {
			dirRel := path.Dir(f.relativePath())
			dirAudioCount[dirRel]++
		}
	}
	Cache.Mu.RUnlock()

	var albums []subAlbum
	for dirRel := range dirAudioCount {
		if alb, ok := buildSubsonicAlbum(dirRel, false); ok {
			albums = append(albums, alb)
		}
	}

	listType := strings.ToLower(r.FormValue("type"))
	switch listType {
	case "newest", "recent":
		sort.Slice(albums, func(i, j int) bool { return albums[i].Created > albums[j].Created })
	case "random":
		rand.Shuffle(len(albums), func(i, j int) { albums[i], albums[j] = albums[j], albums[i] })
	default:
		sort.Slice(albums, func(i, j int) bool { return strings.ToLower(albums[i].Name) < strings.ToLower(albums[j].Name) })
	}

	offset, _ := strconv.Atoi(r.FormValue("offset"))
	size := 50
	if n, err := strconv.Atoi(r.FormValue("size")); err == nil && n > 0 {
		size = n
	}
	if offset >= len(albums) {
		return []subAlbum{}
	}
	if offset < 0 {
		offset = 0
	}
	end := offset + size
	if end > len(albums) {
		end = len(albums)
	}
	return albums[offset:end]
}

func collectAllSubsonicSongs(query string) []subChild {
	lq := strings.ToLower(strings.TrimSpace(query))
	var songs []subChild
	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		if !isAudioFile(f) {
			continue
		}
		if lq != "" && !strings.Contains(strings.ToLower(f.Name), lq) {
			if f.Meta == nil || !strings.Contains(strings.ToLower(f.Meta.Title), lq) {
				continue
			}
		}
		songs = append(songs, fileToSubChild(f))
	}
	Cache.Mu.RUnlock()
	sort.Slice(songs, func(i, j int) bool { return songs[i].Title < songs[j].Title })
	return songs
}

func runSubsonicSearch(r *http.Request) subSearch {
	q := strings.Trim(strings.TrimSpace(r.FormValue("query")), `"`)
	lq := strings.ToLower(q)
	var artists []subArtist
	var albums []subAlbum

	Cache.Mu.RLock()
	var dirs []*File
	for _, f := range Cache.Items {
		if f.IsDir && (lq == "" || strings.Contains(strings.ToLower(f.Name), lq)) {
			dirs = append(dirs, f)
		}
	}
	Cache.Mu.RUnlock()

	for _, d := range dirs {
		rel := d.relativePath()
		id := subsonicEncodeID(rel)
		artists = append(artists, subArtist{ID: id, Name: d.Name, AlbumCount: 1})
		if alb, ok := buildSubsonicAlbum(rel, false); ok && alb.SongCount > 0 {
			albums = append(albums, alb)
		}
	}
	songs := collectAllSubsonicSongs(q)
	if len(songs) > 50 {
		songs = songs[:50]
	}
	return subSearch{Artists: artists, Albums: albums, Songs: songs}
}
