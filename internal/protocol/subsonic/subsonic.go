package subsonic

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/pathutil"
)

const (
	subsonicAPIVersion      = "1.16.1"
	subsonicIgnoredArticles = "The El La Los Las Le Les"
)

var (
	reDiscTrackPrefix = regexp.MustCompile(`^(\d{1,2})[-.](\d{1,3})(?:\s*[-._ ]\s*|\s+)`)
	reTrackPrefix     = regexp.MustCompile(`^(\d{1,3})(?:\s*[-._ ]\s*|\s+)`)
)

type Service struct {
	Cfg        *config.Settings
	Cat        catalog.Reader
	SetHeader  func(http.ResponseWriter)
	StreamFile func(http.ResponseWriter, *http.Request, *catalog.File)
}

func New(
	cfg *config.Settings,
	cat catalog.Reader,
	setHeader func(http.ResponseWriter),
	streamFile func(http.ResponseWriter, *http.Request, *catalog.File),
) *Service {
	return &Service{
		Cfg:        cfg,
		Cat:        cat,
		SetHeader:  setHeader,
		StreamFile: streamFile,
	}
}

func ParseFilenameTrackDisc(name string) (int, int) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if m := reDiscTrackPrefix.FindStringSubmatch(base); len(m) == 3 {
		d, _ := strconv.Atoi(m[1])
		t, _ := strconv.Atoi(m[2])
		return d, t
	}
	if m := reTrackPrefix.FindStringSubmatch(base); len(m) == 2 {
		t, _ := strconv.Atoi(m[1])
		return 0, t
	}
	return 0, 0
}

func EncodeID(relPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(relPath))
}

func DecodeID(id string) (string, bool) {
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

func isAudioFile(f *catalog.File) bool {
	if f == nil || f.IsDir {
		return false
	}
	return strings.HasPrefix(strings.ToLower(f.ContentType), "audio/")
}

func (s *Service) checkAuth(r *http.Request) bool {
	apiKey := s.Cfg.Get("apikey")
	if apiKey == "" || apiKey == "not-set" {
		return true
	}
	if got := r.Header.Get("X-API-Key"); pathutil.SecretEqual(got, apiKey) {
		return true
	}
	if auth := r.Header.Get("Authorization"); pathutil.SecretEqual(strings.TrimPrefix(auth, "Bearer "), apiKey) {
		return true
	}
	_ = r.ParseForm()
	if ak := r.FormValue("apiKey"); pathutil.SecretEqual(ak, apiKey) {
		return true
	}
	if p := r.FormValue("p"); p != "" {
		if strings.HasPrefix(p, "enc:") {
			if dec, err := hex.DecodeString(strings.TrimPrefix(p, "enc:")); err == nil {
				p = string(dec)
			}
		}
		if pathutil.SecretEqual(p, apiKey) {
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

// Envelope is the Subsonic 1.16.1 + OpenSubsonic XSD-compliant wire response root.
type Envelope struct {
	XMLName       xml.Name        `xml:"http://subsonic.org/restapi subsonic-response" json:"-"`
	Status        string          `xml:"status,attr" json:"status"`
	Version       string          `xml:"version,attr" json:"version"`
	Type          string          `xml:"type,attr,omitempty" json:"type,omitempty"`
	ServerVersion string          `xml:"serverVersion,attr,omitempty" json:"serverVersion,omitempty"`
	OpenSubsonic  bool            `xml:"openSubsonic,attr,omitempty" json:"openSubsonic,omitempty"`
	Error         *subError       `xml:"error,omitempty" json:"error,omitempty"`
	License       *subLicense     `xml:"license,omitempty" json:"license,omitempty"`
	Extensions    *subExts        `xml:"openSubsonicExtensions,omitempty" json:"openSubsonicExtensions,omitempty"`
	MusicFolders  *subFolders     `xml:"musicFolders,omitempty" json:"musicFolders,omitempty"`
	Indexes       *subIndexes     `xml:"indexes,omitempty" json:"indexes,omitempty"`
	Artists       *subArtistsID3  `xml:"artists,omitempty" json:"artists,omitempty"`
	Artist        *subArtistID3   `xml:"artist,omitempty" json:"artist,omitempty"`
	Directory     *subDirectory   `xml:"directory,omitempty" json:"directory,omitempty"`
	Album         *subAlbumID3    `xml:"album,omitempty" json:"album,omitempty"`
	AlbumList     *subAlbumListV1 `xml:"albumList,omitempty" json:"albumList,omitempty"`
	AlbumList2    *subAlbumsID3   `xml:"albumList2,omitempty" json:"albumList2,omitempty"`
	RandomSongs   *subSongs       `xml:"randomSongs,omitempty" json:"randomSongs,omitempty"`
	SongsByGenre  *subSongs       `xml:"songsByGenre,omitempty" json:"songsByGenre,omitempty"`
	Genres        *subGenres      `xml:"genres,omitempty" json:"genres,omitempty"`
	SearchResult2 *subSearchV2    `xml:"searchResult2,omitempty" json:"searchResult2,omitempty"`
	SearchResult3 *subSearchID3   `xml:"searchResult3,omitempty" json:"searchResult3,omitempty"`
	Song          *subChild       `xml:"song,omitempty" json:"song,omitempty"`
	Starred       *subSearchV2    `xml:"starred,omitempty" json:"starred,omitempty"`
	Starred2      *subSearchID3   `xml:"starred2,omitempty" json:"starred2,omitempty"`
	Playlists     *subPLists      `xml:"playlists,omitempty" json:"playlists,omitempty"`
	User          *subUser        `xml:"user,omitempty" json:"user,omitempty"`
	ScanStatus    *subScanStatus  `xml:"scanStatus,omitempty" json:"scanStatus,omitempty"`
	ArtistInfo    *subArtistInfo  `xml:"artistInfo,omitempty" json:"artistInfo,omitempty"`
	ArtistInfo2   *subArtistInfo  `xml:"artistInfo2,omitempty" json:"artistInfo2,omitempty"`
	AlbumInfo     *subAlbumInfo   `xml:"albumInfo,omitempty" json:"albumInfo,omitempty"`
	TopSongs      *subSongs       `xml:"topSongs,omitempty" json:"topSongs,omitempty"`
	SimilarSongs  *subSongs       `xml:"similarSongs,omitempty" json:"similarSongs,omitempty"`
	SimilarSongs2 *subSongs       `xml:"similarSongs2,omitempty" json:"similarSongs2,omitempty"`
}

type subScanStatus struct {
	Scanning bool  `xml:"scanning,attr" json:"scanning"`
	Count    int64 `xml:"count,attr,omitempty" json:"count,omitempty"`
}

type subArtistInfo struct {
	Biography      string `xml:"biography,omitempty" json:"biography,omitempty"`
	SmallImageURL  string `xml:"smallImageUrl,omitempty" json:"smallImageUrl,omitempty"`
	MediumImageURL string `xml:"mediumImageUrl,omitempty" json:"mediumImageUrl,omitempty"`
	LargeImageURL  string `xml:"largeImageUrl,omitempty" json:"largeImageUrl,omitempty"`
}

type subAlbumInfo struct {
	Notes          string `xml:"notes,omitempty" json:"notes,omitempty"`
	SmallImageURL  string `xml:"smallImageUrl,omitempty" json:"smallImageUrl,omitempty"`
	MediumImageURL string `xml:"mediumImageUrl,omitempty" json:"mediumImageUrl,omitempty"`
	LargeImageURL  string `xml:"largeImageUrl,omitempty" json:"largeImageUrl,omitempty"`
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
	ID   int    `xml:"id,attr" json:"id"`
	Name string `xml:"name,attr" json:"name"`
}

type subIndexes struct {
	LastModified    int64           `xml:"lastModified,attr" json:"lastModified"`
	IgnoredArticles string          `xml:"ignoredArticles,attr" json:"ignoredArticles"`
	Indexes         []subIndexGroup `xml:"index,omitempty" json:"index,omitempty"`
	Children        []subChild      `xml:"child,omitempty" json:"child,omitempty"`
}

type subIndexGroup struct {
	Name    string           `xml:"name,attr" json:"name"`
	Artists []subIndexArtist `xml:"artist,omitempty" json:"artist,omitempty"`
}

type subIndexArtist struct {
	ID       string `xml:"id,attr" json:"id"`
	Name     string `xml:"name,attr" json:"name"`
	CoverArt string `xml:"-" json:"coverArt,omitempty"`
}

type subArtistsID3 struct {
	IgnoredArticles string             `xml:"ignoredArticles,attr" json:"ignoredArticles"`
	Indexes         []subIndexGroupID3 `xml:"index,omitempty" json:"index,omitempty"`
}

type subIndexGroupID3 struct {
	Name    string         `xml:"name,attr" json:"name"`
	Artists []subArtistID3 `xml:"artist,omitempty" json:"artist,omitempty"`
}

type subArtistID3 struct {
	ID         string        `xml:"id,attr" json:"id"`
	Name       string        `xml:"name,attr" json:"name"`
	CoverArt   string        `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	AlbumCount int           `xml:"albumCount,attr" json:"albumCount"`
	Albums     []subAlbumID3 `xml:"album,omitempty" json:"album,omitempty"`
}

type subDirectory struct {
	ID       string     `xml:"id,attr" json:"id"`
	Parent   string     `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Name     string     `xml:"name,attr" json:"name"`
	Children []subChild `xml:"child,omitempty" json:"child,omitempty"`
}

type subAlbumsID3 struct {
	Albums []subAlbumID3 `xml:"album,omitempty" json:"album,omitempty"`
}

type subAlbumListV1 struct {
	Albums []subChild `xml:"album,omitempty" json:"album,omitempty"`
}

type subAlbumID3 struct {
	ID        string     `xml:"id,attr" json:"id"`
	Name      string     `xml:"name,attr" json:"name"`
	Artist    string     `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	ArtistID  string     `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	CoverArt  string     `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	SongCount int        `xml:"songCount,attr" json:"songCount"`
	Duration  int        `xml:"duration,attr" json:"duration"`
	Created   string     `xml:"created,attr" json:"created"`
	Year      int        `xml:"year,attr,omitempty" json:"year,omitempty"`
	Genre     string     `xml:"genre,attr,omitempty" json:"genre,omitempty"`
	Songs     []subChild `xml:"song,omitempty" json:"song,omitempty"`
}

type subSongs struct {
	Songs []subChild `xml:"song,omitempty" json:"song,omitempty"`
}

type subGenres struct {
	Genres []subGenre `xml:"genre,omitempty" json:"genre,omitempty"`
}

type subGenre struct {
	SongCount  int    `xml:"songCount,attr" json:"songCount"`
	AlbumCount int    `xml:"albumCount,attr" json:"albumCount"`
	Value      string `xml:",chardata" json:"value"`
}

type subSearchID3 struct {
	Artists []subArtistID3 `xml:"artist,omitempty" json:"artist,omitempty"`
	Albums  []subAlbumID3  `xml:"album,omitempty" json:"album,omitempty"`
	Songs   []subChild     `xml:"song,omitempty" json:"song,omitempty"`
}

type subSearchV2 struct {
	Artists []subIndexArtist `xml:"artist,omitempty" json:"artist,omitempty"`
	Albums  []subChild       `xml:"album,omitempty" json:"album,omitempty"`
	Songs   []subChild       `xml:"song,omitempty" json:"song,omitempty"`
}

type subPLists struct {
	Playlists []any `xml:"playlist,omitempty" json:"playlist,omitempty"`
}

type subUser struct {
	Username            string `xml:"username,attr" json:"username"`
	ScrobblingEnabled   bool   `xml:"scrobblingEnabled,attr" json:"scrobblingEnabled"`
	AdminRole           bool   `xml:"adminRole,attr" json:"adminRole"`
	SettingsRole        bool   `xml:"settingsRole,attr" json:"settingsRole"`
	DownloadRole        bool   `xml:"downloadRole,attr" json:"downloadRole"`
	UploadRole          bool   `xml:"uploadRole,attr" json:"uploadRole"`
	PlaylistRole        bool   `xml:"playlistRole,attr" json:"playlistRole"`
	CoverArtRole        bool   `xml:"coverArtRole,attr" json:"coverArtRole"`
	CommentRole         bool   `xml:"commentRole,attr" json:"commentRole"`
	PodcastRole         bool   `xml:"podcastRole,attr" json:"podcastRole"`
	StreamRole          bool   `xml:"streamRole,attr" json:"streamRole"`
	JukeboxRole         bool   `xml:"jukeboxRole,attr" json:"jukeboxRole"`
	ShareRole           bool   `xml:"shareRole,attr" json:"shareRole"`
	VideoConversionRole bool   `xml:"videoConversionRole,attr" json:"videoConversionRole"`
}

type subChild struct {
	ID          string `xml:"id,attr" json:"id"`
	Parent      string `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	IsDir       bool   `xml:"isDir,attr" json:"isDir"`
	Title       string `xml:"title,attr" json:"title"`
	Album       string `xml:"album,attr,omitempty" json:"album,omitempty"`
	Artist      string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	Track       int    `xml:"track,attr,omitempty" json:"track,omitempty"`
	Year        int    `xml:"year,attr,omitempty" json:"year,omitempty"`
	Genre       string `xml:"genre,attr,omitempty" json:"genre,omitempty"`
	CoverArt    string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Size        int64  `xml:"size,attr,omitempty" json:"size,omitempty"`
	ContentType string `xml:"contentType,attr,omitempty" json:"contentType,omitempty"`
	Suffix      string `xml:"suffix,attr,omitempty" json:"suffix,omitempty"`
	Duration    int    `xml:"duration,attr,omitempty" json:"duration,omitempty"`
	BitRate     int    `xml:"bitRate,attr,omitempty" json:"bitRate,omitempty"`
	Path        string `xml:"path,attr,omitempty" json:"path,omitempty"`
	IsVideo     bool   `xml:"isVideo,attr,omitempty" json:"isVideo,omitempty"`
	DiscNumber  int    `xml:"discNumber,attr,omitempty" json:"discNumber,omitempty"`
	Created     string `xml:"created,attr,omitempty" json:"created,omitempty"`
	AlbumID     string `xml:"albumId,attr,omitempty" json:"albumId,omitempty"`
	ArtistID    string `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	Type        string `xml:"type,attr,omitempty" json:"type,omitempty"`
	rawName     string `xml:"-" json:"-"`
}

func writeSubsonic(w http.ResponseWriter, r *http.Request, env Envelope) {
	if env.Status == "" {
		env.Status = "ok"
	}
	env.Version = subsonicAPIVersion

	format := strings.ToLower(r.FormValue("f"))
	if format == "json" || format == "jsonp" {
		env.Type = "silo"
		env.ServerVersion = config.Version()
		env.OpenSubsonic = true
		payload := map[string]any{"subsonic-response": env}
		if env.Extensions != nil {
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

	env.Type = "silo"
	env.ServerVersion = config.Version()
	env.OpenSubsonic = true
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(env)
}

func writeSubsonicErr(w http.ResponseWriter, r *http.Request, code int, msg string) {
	writeSubsonic(w, r, Envelope{
		Status: "failed",
		Error:  &subError{Code: code, Message: msg},
	})
}

func (s *Service) Handler(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("subsonic") != "true" {
		http.NotFound(w, r)
		return
	}
	if s.SetHeader != nil {
		s.SetHeader(w)
	}
	_ = r.ParseForm()

	if !s.checkAuth(r) {
		writeSubsonicErr(w, r, 40, "Wrong username or password")
		return
	}

	action := strings.TrimPrefix(r.URL.Path, "/rest/")
	action = strings.TrimSuffix(action, ".view")
	action = strings.Trim(action, "/")

	snap := s.Cat.Load()

	switch action {
	case "ping":
		writeSubsonic(w, r, Envelope{})
	case "getLicense":
		writeSubsonic(w, r, Envelope{License: &subLicense{Valid: true}})
	case "getOpenSubsonicExtensions":
		writeSubsonic(w, r, Envelope{
			Extensions: &subExts{
				Items: []subExt{
					{Name: "formPost", Versions: []int{1}},
					{Name: "apiKeyAuthentication", Versions: []int{1}},
				},
			},
		})
	case "getMusicFolders":
		writeSubsonic(w, r, Envelope{
			MusicFolders: &subFolders{
				Folders: []subFolder{{ID: 1, Name: "Silo Library"}},
			},
		})
	case "getIndexes":
		idx, rootTracks := buildSubsonicIndexes(snap)
		writeSubsonic(w, r, Envelope{
			Indexes: &subIndexes{
				LastModified:    snap.Cycle / 1e9,
				IgnoredArticles: subsonicIgnoredArticles,
				Indexes:         idx,
				Children:        rootTracks,
			},
		})
	case "getArtists":
		idxID3 := buildSubsonicArtistsID3(snap)
		writeSubsonic(w, r, Envelope{
			Artists: &subArtistsID3{
				IgnoredArticles: subsonicIgnoredArticles,
				Indexes:         idxID3,
			},
		})
	case "getArtist":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Artist not found")
			return
		}
		art, ok := buildSubsonicArtistID3(snap, rel)
		if !ok {
			writeSubsonicErr(w, r, 70, "Artist not found")
			return
		}
		writeSubsonic(w, r, Envelope{Artist: &art})
	case "getMusicDirectory":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Directory not found")
			return
		}
		dir, ok := buildSubsonicDirectory(snap, rel)
		if !ok {
			writeSubsonicErr(w, r, 70, "Directory not found")
			return
		}
		writeSubsonic(w, r, Envelope{Directory: &dir})
	case "getAlbum":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Album not found")
			return
		}
		alb, ok := buildSubsonicAlbumID3(snap, rel, true)
		if !ok {
			writeSubsonicErr(w, r, 70, "Album not found")
			return
		}
		writeSubsonic(w, r, Envelope{Album: &alb})
	case "getAlbumList2":
		albums := buildSubsonicAlbumListID3(snap, r)
		writeSubsonic(w, r, Envelope{AlbumList2: &subAlbumsID3{Albums: albums}})
	case "getAlbumList":
		albums := buildSubsonicAlbumListID3(snap, r)
		v1 := make([]subChild, 0, len(albums))
		for _, a := range albums {
			v1 = append(v1, subChild{
				ID:       a.ID,
				Parent:   a.ArtistID,
				IsDir:    true,
				Title:    a.Name,
				Album:    a.Name,
				Artist:   a.Artist,
				CoverArt: a.CoverArt,
				Year:     a.Year,
				Genre:    a.Genre,
				Created:  a.Created,
			})
		}
		writeSubsonic(w, r, Envelope{AlbumList: &subAlbumListV1{Albums: v1}})
	case "getRandomSongs":
		size := 20
		if n, err := strconv.Atoi(r.FormValue("size")); err == nil && n > 0 {
			size = n
		}
		songs := append([]subChild(nil), Music(snap).songs...)
		rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
		if len(songs) > size {
			songs = songs[:size]
		}
		writeSubsonic(w, r, Envelope{RandomSongs: &subSongs{Songs: songs}})
	case "getGenres":
		genres := buildSubsonicGenres(snap)
		writeSubsonic(w, r, Envelope{Genres: &subGenres{Genres: genres}})
	case "getSongsByGenre":
		want := strings.ToLower(strings.TrimSpace(r.FormValue("genre")))
		all := Music(snap).songs
		var filtered []subChild
		for _, song := range all {
			if want == "" || strings.EqualFold(song.Genre, want) || (want == "library" && song.Genre == "") {
				filtered = append(filtered, song)
			}
		}
		writeSubsonic(w, r, Envelope{SongsByGenre: &subSongs{Songs: filtered}})
	case "search3":
		res := runSubsonicSearchID3(snap, r)
		writeSubsonic(w, r, Envelope{SearchResult3: &res})
	case "search2":
		id3Res := runSubsonicSearchID3(snap, r)
		v2 := subSearchV2{Songs: id3Res.Songs}
		for _, a := range id3Res.Artists {
			v2.Artists = append(v2.Artists, subIndexArtist{ID: a.ID, Name: a.Name, CoverArt: a.CoverArt})
		}
		for _, alb := range id3Res.Albums {
			v2.Albums = append(v2.Albums, subChild{
				ID:       alb.ID,
				Parent:   alb.ArtistID,
				IsDir:    true,
				Title:    alb.Name,
				Album:    alb.Name,
				Artist:   alb.Artist,
				CoverArt: alb.CoverArt,
			})
		}
		writeSubsonic(w, r, Envelope{SearchResult2: &v2})
	case "getSong":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			writeSubsonicErr(w, r, 70, "Song not found")
			return
		}
		f, found := snap.Get(rel)
		if !found || f.IsDir {
			writeSubsonicErr(w, r, 70, "Song not found")
			return
		}
		ch := fileToSubChild(snap, f)
		writeSubsonic(w, r, Envelope{Song: &ch})
	case "stream", "download":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, found := snap.Get(rel)
		if !found || f.IsDir {
			http.NotFound(w, r)
			return
		}
		s.StreamFile(w, r, f)
	case "getCoverArt":
		rel, ok := DecodeID(r.FormValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		artFile := findCoverArt(snap, rel)
		if artFile == nil {
			http.NotFound(w, r)
			return
		}
		s.StreamFile(w, r, artFile)
	case "getStarred2":
		writeSubsonic(w, r, Envelope{Starred2: &subSearchID3{}})
	case "getStarred":
		writeSubsonic(w, r, Envelope{Starred: &subSearchV2{}})
	case "getPlaylists":
		writeSubsonic(w, r, Envelope{Playlists: &subPLists{}})
	case "getUser":
		u := r.FormValue("username")
		if u == "" {
			u = r.FormValue("u")
		}
		if u == "" {
			u = "silo"
		}
		writeSubsonic(w, r, Envelope{
			User: &subUser{
				Username:          u,
				ScrobblingEnabled: false,
				DownloadRole:      true,
				StreamRole:        true,
				CoverArtRole:      true,
				UploadRole:        s.Cfg.Get("readonly") != "true",
			},
		})
	case "getScanStatus":
		writeSubsonic(w, r, Envelope{
			ScanStatus: &subScanStatus{Scanning: false, Count: int64(len(snap.Items))},
		})
	case "getArtistInfo":
		writeSubsonic(w, r, Envelope{ArtistInfo: &subArtistInfo{}})
	case "getArtistInfo2":
		writeSubsonic(w, r, Envelope{ArtistInfo2: &subArtistInfo{}})
	case "getAlbumInfo", "getAlbumInfo2":
		writeSubsonic(w, r, Envelope{AlbumInfo: &subAlbumInfo{}})
	case "getTopSongs":
		artistQuery := strings.TrimSpace(r.FormValue("artist"))
		songs := collectAllSubsonicSongs(snap, artistQuery)
		count := 20
		if n, err := strconv.Atoi(r.FormValue("count")); err == nil && n > 0 {
			count = n
		}
		if len(songs) > count {
			songs = songs[:count]
		}
		writeSubsonic(w, r, Envelope{TopSongs: &subSongs{Songs: songs}})
	case "getSimilarSongs":
		writeSubsonic(w, r, Envelope{SimilarSongs: &subSongs{}})
	case "getSimilarSongs2":
		writeSubsonic(w, r, Envelope{SimilarSongs2: &subSongs{}})
	case "scrobble", "star", "unstar", "setRating", "savePlayQueue", "getPlayQueue":
		writeSubsonic(w, r, Envelope{})
	default:
		writeSubsonicErr(w, r, 0, "Unsupported Subsonic method: "+action)
	}
}

// MusicIndex is the Subsonic projection of one immutable catalog.Snapshot.
type MusicIndex struct {
	tracks       map[string][]*catalog.File
	albumDirs    []string
	artistAlbums map[string][]string
	artistNames  map[string]string
	albums       map[string]subAlbumID3
	albumSongs   map[string][]subChild
	songs        []subChild
	genres       []subGenre
}

// Music returns the Subsonic index for snap, building and memoizing it on first use.
func Music(snap *catalog.Snapshot) *MusicIndex {
	return snap.MemoizeMusic(func(s *catalog.Snapshot) any {
		return buildMusicIndex(s)
	}).(*MusicIndex)
}

func buildMusicIndex(snap *catalog.Snapshot) *MusicIndex {
	m := &MusicIndex{
		tracks:       make(map[string][]*catalog.File),
		artistAlbums: make(map[string][]string),
		artistNames:  make(map[string]string),
		albums:       make(map[string]subAlbumID3),
		albumSongs:   make(map[string][]subChild),
	}
	for key, f := range snap.Items {
		if isAudioFile(f) {
			dir := path.Dir(key)
			m.tracks[dir] = append(m.tracks[dir], f)
		}
	}
	for dir, files := range m.tracks {
		sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
		m.albumDirs = append(m.albumDirs, dir)
	}
	sort.Strings(m.albumDirs)

	for _, albRel := range m.albumDirs {
		if albRel == "/" {
			continue
		}
		segs := pathutil.RemoveEmpty(strings.Split(albRel, "/"))
		artRel := "/" + segs[0]
		if len(segs) > 1 {
			artRel = "/" + strings.Join(segs[:len(segs)-1], "/")
		}
		m.artistAlbums[artRel] = append(m.artistAlbums[artRel], albRel)
	}
	for artRel, albRels := range m.artistAlbums {
		m.artistNames[artRel] = path.Base(artRel)
	findName:
		for _, albRel := range albRels {
			for _, f := range m.tracks[albRel] {
				if f.Meta != nil && f.Meta.Artist != "" {
					m.artistNames[artRel] = f.Meta.Artist
					break findName
				}
			}
		}
	}

	genreCounts := make(map[string]int)
	genreAlbums := make(map[string]map[string]bool)
	for _, albRel := range m.albumDirs {
		alb, songs := buildAlbum(snap, albRel, m.tracks[albRel])
		m.albums[albRel] = alb
		m.albumSongs[albRel] = songs
		m.songs = append(m.songs, songs...)
		for _, song := range songs {
			g := song.Genre
			if g == "" {
				g = "Library"
			}
			genreCounts[g]++
			if genreAlbums[g] == nil {
				genreAlbums[g] = make(map[string]bool)
			}
			genreAlbums[g][song.AlbumID] = true
		}
	}
	sortSubsonicTracks(m.songs)
	m.genres = make([]subGenre, 0, len(genreCounts))
	for g, cnt := range genreCounts {
		m.genres = append(m.genres, subGenre{Value: g, SongCount: cnt, AlbumCount: len(genreAlbums[g])})
	}
	sort.Slice(m.genres, func(i, j int) bool {
		if m.genres[i].SongCount != m.genres[j].SongCount {
			return m.genres[i].SongCount > m.genres[j].SongCount
		}
		return m.genres[i].Value < m.genres[j].Value
	})
	return m
}

func buildAlbum(snap *catalog.Snapshot, rel string, files []*catalog.File) (subAlbumID3, []subChild) {
	name := "Root Tracks"
	id := "1"
	modUnix := snap.Cycle / 1e9

	segs := pathutil.RemoveEmpty(strings.Split(rel, "/"))
	artist, artistRel, albumFromDir, _ := resolveArtistAndAlbumFromDirs(segs)
	artistID := "1"
	if artistRel != "/" {
		artistID = EncodeID(artistRel)
	}
	if rel != "/" {
		name = albumFromDir
		id = EncodeID(rel)
		if d, ok := snap.Get(rel); ok {
			modUnix = d.ModDate
		}
	}

	songs := make([]subChild, 0, len(files))
	totalDuration := 0
	albumYear := 0
	albumGenre := ""
	for _, f := range files {
		ch := fileToSubChild(snap, f)
		totalDuration += ch.Duration
		if albumYear == 0 && ch.Year > 0 {
			albumYear = ch.Year
		}
		if albumGenre == "" && ch.Genre != "" {
			albumGenre = ch.Genre
		}
		if f.Meta != nil {
			if f.Meta.Album != "" {
				name = f.Meta.Album
			}
			if f.Meta.Artist != "" {
				artist = f.Meta.Artist
			}
		}
		songs = append(songs, ch)
	}
	sortSubsonicTracks(songs)

	alb := subAlbumID3{
		ID:        id,
		Name:      name,
		Artist:    artist,
		ArtistID:  artistID,
		SongCount: len(songs),
		Duration:  totalDuration,
		Year:      albumYear,
		Genre:     albumGenre,
		Created:   time.Unix(modUnix, 0).UTC().Format(time.RFC3339),
	}
	if findCoverArt(snap, rel) != nil {
		alb.CoverArt = id
	}
	return alb, songs
}

func resolveArtistAndAlbumFromDirs(dirs []string) (artistName, artistRel, albumName, albumRel string) {
	switch len(dirs) {
	case 0:
		return "Silo", "/", "Silo", "/"
	case 1:
		rel := "/" + dirs[0]
		return dirs[0], rel, dirs[0], rel
	default:
		artDirs := dirs[:len(dirs)-1]
		return dirs[len(dirs)-2], "/" + strings.Join(artDirs, "/"), dirs[len(dirs)-1], "/" + strings.Join(dirs, "/")
	}
}

func fileToSubChild(snap *catalog.Snapshot, f *catalog.File) subChild {
	rel := f.RelativePath()
	id := EncodeID(rel)
	dirs := pathutil.RemoveEmpty(strings.Split(pathutil.ToSlashPath(f.RelPath), "/"))
	artistName, artistRel, albumName, albumRel := resolveArtistAndAlbumFromDirs(dirs)

	parentID := "1"
	artistID := "1"
	if albumRel != "/" {
		parentID = EncodeID(albumRel)
	}
	if artistRel != "/" {
		artistID = EncodeID(artistRel)
	}

	disc, track := ParseFilenameTrackDisc(f.Name)
	title := strings.TrimSuffix(f.Name, filepath.Ext(f.Name))
	if f.IsDir {
		title = f.Name
	}

	var year, dur, br int
	var genre string
	if f.Meta != nil {
		if f.Meta.Title != "" {
			title = f.Meta.Title
		}
		if f.Meta.Artist != "" {
			artistName = f.Meta.Artist
		}
		if f.Meta.Album != "" {
			albumName = f.Meta.Album
		}
		if f.Meta.Genre != "" {
			genre = f.Meta.Genre
		}
		if f.Meta.Track > 0 {
			track = f.Meta.Track
		}
		if f.Meta.Disc > 0 {
			disc = f.Meta.Disc
		}
		if f.Meta.Year > 0 {
			year = f.Meta.Year
		}
		if f.Meta.DurationSec > 0 {
			dur = int(math.Round(f.Meta.DurationSec))
			if dur == 0 {
				dur = 1
			}
		}
		if f.Meta.BitrateKbps > 0 {
			br = f.Meta.BitrateKbps
		}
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
		Track:       track,
		DiscNumber:  disc,
		Year:        year,
		Genre:       genre,
		Duration:    dur,
		BitRate:     br,
		Size:        f.Size,
		ContentType: f.ContentType,
		Suffix:      ext,
		Path:        strings.TrimLeft(rel, "/"),
		Type:        "music",
		Created:     created,
		rawName:     f.Name,
	}

	if findCoverArt(snap, rel) != nil {
		ch.CoverArt = id
	}
	return ch
}

func sortSubsonicTracks(songs []subChild) {
	sort.Slice(songs, func(i, j int) bool {
		if songs[i].DiscNumber != songs[j].DiscNumber {
			return songs[i].DiscNumber < songs[j].DiscNumber
		}
		if songs[i].Track != songs[j].Track {
			if songs[i].Track == 0 {
				return false
			}
			if songs[j].Track == 0 {
				return true
			}
			return songs[i].Track < songs[j].Track
		}
		return strings.ToLower(songs[i].rawName) < strings.ToLower(songs[j].rawName)
	})
}

func findCoverArt(snap *catalog.Snapshot, rel string) *catalog.File {
	if f, ok := snap.Get(rel); ok {
		if !f.IsDir && strings.HasPrefix(f.ContentType, "image/") && !strings.HasSuffix(f.Name, catalog.CoverSidecarSuffix) {
			return f
		}
		if !f.IsDir {
			if art := resolveFileSidecarCover(snap, f); art != nil {
				return art
			}
			rel = path.Dir(rel)
		}
	}

	for _, cand := range []string{"cover.jpg", "cover.jpeg", "cover.png", "folder.jpg", "front.jpg"} {
		if img, ok := snap.Get(path.Join(rel, cand)); ok && !img.IsDir {
			return img
		}
	}
	for _, item := range snap.Children(rel) {
		if !isAudioFile(item) {
			continue
		}
		if art := resolveFileSidecarCover(snap, item); art != nil {
			return art
		}
	}
	return nil
}

func resolveFileSidecarCover(snap *catalog.Snapshot, f *catalog.File) *catalog.File {
	if f.CoverFile != nil {
		return f.CoverFile
	}
	if f.Meta != nil && f.Meta.CoverArt != "" {
		if art, ok := snap.Get(f.Meta.CoverArt); ok && !art.IsDir {
			return art
		}
		if f.AbsPath == "" {
			s3CoverKey := strings.TrimLeft(f.Meta.CoverArt, "/")
			return &catalog.File{
				Name:        path.Base(s3CoverKey),
				RelPath:     path.Dir(f.Meta.CoverArt),
				ContentType: "image/jpeg",
				ModDate:     f.ModDate,
				StorageKey:  s3CoverKey,
			}
		}
	}
	return nil
}

func indexLetterFor(name string) string {
	r := []rune(strings.ToUpper(strings.TrimSpace(name)))
	if len(r) > 0 && unicode.IsLetter(r[0]) {
		return string(r[0])
	}
	return "#"
}

func artistDisplayNameFromIndex(m *MusicIndex, artRel string, albRels []string) string {
	if name, ok := m.artistNames[artRel]; ok && name != "" {
		return name
	}
	for _, albRel := range albRels {
		for _, f := range m.tracks[albRel] {
			if f.Meta != nil && f.Meta.Artist != "" {
				return f.Meta.Artist
			}
		}
	}
	return path.Base(artRel)
}

func buildSubsonicIndexes(snap *catalog.Snapshot) ([]subIndexGroup, []subChild) {
	m := Music(snap)
	rootAudio := append([]subChild(nil), m.albumSongs["/"]...)

	byLetter := make(map[string][]subIndexArtist)
	for artRel, albRels := range m.artistAlbums {
		name := artistDisplayNameFromIndex(m, artRel, albRels)
		id := EncodeID(artRel)
		entry := subIndexArtist{ID: id, Name: name}
		if findCoverArt(snap, artRel) != nil {
			entry.CoverArt = id
		}
		letter := indexLetterFor(name)
		byLetter[letter] = append(byLetter[letter], entry)
	}

	letters := make([]string, 0, len(byLetter))
	for k := range byLetter {
		letters = append(letters, k)
	}
	sort.Strings(letters)

	out := make([]subIndexGroup, 0, len(letters))
	for _, k := range letters {
		arts := byLetter[k]
		sort.Slice(arts, func(i, j int) bool { return strings.ToLower(arts[i].Name) < strings.ToLower(arts[j].Name) })
		out = append(out, subIndexGroup{Name: k, Artists: arts})
	}
	return out, rootAudio
}

func buildSubsonicArtistsID3(snap *catalog.Snapshot) []subIndexGroupID3 {
	m := Music(snap)
	byLetter := make(map[string][]subArtistID3)
	for artRel, albums := range m.artistAlbums {
		name := artistDisplayNameFromIndex(m, artRel, albums)
		id := EncodeID(artRel)
		entry := subArtistID3{
			ID:         id,
			Name:       name,
			AlbumCount: len(albums),
		}
		if findCoverArt(snap, artRel) != nil {
			entry.CoverArt = id
		}
		letter := indexLetterFor(name)
		byLetter[letter] = append(byLetter[letter], entry)
	}

	letters := make([]string, 0, len(byLetter))
	for k := range byLetter {
		letters = append(letters, k)
	}
	sort.Strings(letters)

	out := make([]subIndexGroupID3, 0, len(letters))
	for _, k := range letters {
		arts := byLetter[k]
		sort.Slice(arts, func(i, j int) bool { return strings.ToLower(arts[i].Name) < strings.ToLower(arts[j].Name) })
		out = append(out, subIndexGroupID3{Name: k, Artists: arts})
	}
	return out
}

func buildSubsonicArtistID3(snap *catalog.Snapshot, rel string) (subArtistID3, bool) {
	if rel == "/" {
		alb, _ := buildSubsonicAlbumID3(snap, "/", false)
		return subArtistID3{ID: "1", Name: "Silo Library", AlbumCount: 1, Albums: []subAlbumID3{alb}}, true
	}
	d, ok := snap.Get(rel)
	if !ok || !d.IsDir {
		return subArtistID3{}, false
	}

	m := Music(snap)
	albRels := m.artistAlbums[rel]
	if len(albRels) == 0 {
		prefix := rel + "/"
		for _, cand := range m.albumDirs {
			if cand == rel || strings.HasPrefix(cand, prefix) {
				albRels = append(albRels, cand)
			}
		}
	}

	var albums []subAlbumID3
	for _, ar := range albRels {
		if alb, ok := m.albums[ar]; ok && alb.SongCount > 0 {
			albums = append(albums, alb)
		}
	}
	sort.Slice(albums, func(i, j int) bool { return albums[i].Name < albums[j].Name })

	id := EncodeID(rel)
	dispName := artistDisplayNameFromIndex(m, rel, albRels)
	if dispName == "" {
		dispName = d.Name
	}
	art := subArtistID3{
		ID:         id,
		Name:       dispName,
		AlbumCount: len(albums),
		Albums:     albums,
	}
	if findCoverArt(snap, rel) != nil {
		art.CoverArt = id
	}
	return art, true
}

func buildSubsonicDirectory(snap *catalog.Snapshot, rel string) (subDirectory, bool) {
	name := "Silo Library"
	parentID := ""
	id := "1"
	if rel != "/" {
		f, ok := snap.Get(rel)
		if !ok || !f.IsDir {
			return subDirectory{}, false
		}
		name = f.Name
		id = EncodeID(rel)
		p := path.Dir(strings.TrimRight(rel, "/"))
		if p == "/" || p == "." {
			parentID = "1"
		} else {
			parentID = EncodeID(p)
		}
	}

	kids := snap.Children(rel)
	var subDirs []subChild
	var tracks []subChild
	for _, item := range kids {
		if item.IsDir {
			subDirs = append(subDirs, fileToSubChild(snap, item))
		} else if isAudioFile(item) {
			tracks = append(tracks, fileToSubChild(snap, item))
		}
	}

	sort.Slice(subDirs, func(i, j int) bool { return strings.ToLower(subDirs[i].Title) < strings.ToLower(subDirs[j].Title) })
	sortSubsonicTracks(tracks)
	children := append(subDirs, tracks...)
	return subDirectory{ID: id, Parent: parentID, Name: name, Children: children}, true
}

func buildSubsonicAlbumID3(snap *catalog.Snapshot, rel string, includeSongs bool) (subAlbumID3, bool) {
	if rel != "/" {
		if d, ok := snap.Get(rel); !ok || !d.IsDir {
			return subAlbumID3{}, false
		}
	}
	m := Music(snap)
	if alb, ok := m.albums[rel]; ok {
		if includeSongs {
			alb.Songs = append([]subChild(nil), m.albumSongs[rel]...)
		}
		return alb, true
	}
	alb, songs := buildAlbum(snap, rel, nil)
	if includeSongs {
		alb.Songs = songs
	}
	return alb, true
}

func buildSubsonicAlbumListID3(snap *catalog.Snapshot, r *http.Request) []subAlbumID3 {
	m := Music(snap)
	albums := make([]subAlbumID3, 0, len(m.albumDirs))
	for _, dirRel := range m.albumDirs {
		if alb, ok := m.albums[dirRel]; ok && alb.SongCount > 0 {
			albums = append(albums, alb)
		}
	}

	listType := strings.ToLower(r.FormValue("type"))
	switch listType {
	case "newest", "recent":
		sort.Slice(albums, func(i, j int) bool { return albums[i].Created > albums[j].Created })
	case "alphabeticalbyartist":
		sort.Slice(albums, func(i, j int) bool {
			if !strings.EqualFold(albums[i].Artist, albums[j].Artist) {
				return strings.ToLower(albums[i].Artist) < strings.ToLower(albums[j].Artist)
			}
			return strings.ToLower(albums[i].Name) < strings.ToLower(albums[j].Name)
		})
	case "byyear":
		fromY, _ := strconv.Atoi(r.FormValue("fromYear"))
		toY, _ := strconv.Atoi(r.FormValue("toYear"))
		if fromY > 0 && toY > 0 {
			lo, hi := fromY, toY
			if lo > hi {
				lo, hi = hi, lo
			}
			var filtered []subAlbumID3
			for _, a := range albums {
				if a.Year >= lo && a.Year <= hi {
					filtered = append(filtered, a)
				}
			}
			albums = filtered
		}
		sort.Slice(albums, func(i, j int) bool { return albums[i].Year < albums[j].Year })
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
	if offset < 0 {
		offset = 0
	}
	if offset >= len(albums) {
		return []subAlbumID3{}
	}
	end := len(albums)
	if size < end-offset {
		end = offset + size
	}
	return albums[offset:end]
}

func buildSubsonicGenres(snap *catalog.Snapshot) []subGenre {
	return append([]subGenre(nil), Music(snap).genres...)
}

func collectAllSubsonicSongs(snap *catalog.Snapshot, query string) []subChild {
	all := Music(snap).songs
	lq := strings.ToLower(strings.TrimSpace(query))
	if lq == "" {
		return append([]subChild(nil), all...)
	}
	var songs []subChild
	for _, ch := range all {
		match := strings.Contains(strings.ToLower(ch.rawName), lq) ||
			strings.Contains(strings.ToLower(ch.Title), lq) ||
			strings.Contains(strings.ToLower(ch.Artist), lq) ||
			strings.Contains(strings.ToLower(ch.Album), lq)
		if match {
			songs = append(songs, ch)
		}
	}
	return songs
}

func runSubsonicSearchID3(snap *catalog.Snapshot, r *http.Request) subSearchID3 {
	m := Music(snap)
	q := strings.Trim(strings.TrimSpace(r.FormValue("query")), `"`)
	lq := strings.ToLower(q)
	var artists []subArtistID3
	var albums []subAlbumID3

	for artRel, albRels := range m.artistAlbums {
		folderName := path.Base(artRel)
		dispName := artistDisplayNameFromIndex(m, artRel, albRels)
		if lq == "" || strings.Contains(strings.ToLower(dispName), lq) || strings.Contains(strings.ToLower(folderName), lq) {
			id := EncodeID(artRel)
			art := subArtistID3{ID: id, Name: dispName, AlbumCount: len(albRels)}
			if findCoverArt(snap, artRel) != nil {
				art.CoverArt = id
			}
			artists = append(artists, art)
		}
	}
	sort.Slice(artists, func(i, j int) bool { return artists[i].Name < artists[j].Name })

	for _, albRel := range m.albumDirs {
		if alb, ok := m.albums[albRel]; ok && alb.SongCount > 0 {
			if lq == "" || strings.Contains(strings.ToLower(alb.Name), lq) || strings.Contains(strings.ToLower(alb.Artist), lq) {
				albums = append(albums, alb)
			}
		}
	}
	sort.Slice(albums, func(i, j int) bool { return albums[i].Name < albums[j].Name })

	songs := collectAllSubsonicSongs(snap, q)
	if len(songs) > 50 {
		songs = songs[:50]
	}
	return subSearchID3{Artists: artists, Albums: albums, Songs: songs}
}
