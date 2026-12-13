package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"

	"github.com/supersonic-app/go-subsonic/subsonic"
)

func main() {
	url := os.Getenv("SILO_URL")
	if url == "" {
		url = "http://silo:8000"
	}
	client := &subsonic.Client{
		Client:       &http.Client{},
		ClientName:   "supersonic-conformance",
		BaseUrl:      url,
		User:         "silo",
		PasswordAuth: false, // forces salted MD5 token (t + s) auth!
	}

	if err := client.Authenticate("silo-gate-secret"); err != nil {
		fatalf("go-subsonic salted MD5 Authenticate() failed: %v", err)
	}
	pingResp, err := client.Ping()
	if err != nil || pingResp == nil || !pingResp.OpenSubsonic {
		fatalf("go-subsonic Ping() failed against %s: err=%v resp=%+v", url, err, pingResp)
	}

	// Wrong password MUST fail authentication
	badClient := &subsonic.Client{
		Client:       &http.Client{},
		ClientName:   "supersonic-bad-auth",
		BaseUrl:      url,
		User:         "silo",
		PasswordAuth: false,
	}
	if err := badClient.Authenticate("wrong-password"); err == nil {
		fatalf("expected go-subsonic Authenticate(wrong-password) to fail, but it succeeded")
	}

	folders, err := client.GetMusicFolders()
	if err != nil || len(folders) == 0 {
		fatalf("GetMusicFolders failed: err=%v folders=%+v", err, folders)
	}

	artists, err := client.GetArtists(nil)
	if err != nil || len(artists.Index) == 0 {
		fatalf("GetArtists failed: err=%v artists=%+v", err, artists)
	}
	var daftID string
	for _, idx := range artists.Index {
		for _, a := range idx.Artist {
			if a.Name == "Daft Punk" {
				daftID = a.ID
			}
		}
	}
	if daftID == "" {
		fatalf("expected canonical tag artist 'Daft Punk' in GetArtists, got %+v", artists.Index)
	}

	artistFull, err := client.GetArtist(daftID)
	if err != nil || len(artistFull.Album) != 1 || artistFull.Album[0].Name != "Discovery" {
		fatalf("GetArtist(%s) failed: err=%v artist=%+v", daftID, err, artistFull)
	}

	album, err := client.GetAlbum(artistFull.Album[0].ID)
	if err != nil || len(album.Song) != 3 {
		fatalf("GetAlbum failed: err=%v songs=%d", err, len(album.Song))
	}
	wantTracks := []int{2, 3, 11}
	wantTitles := []string{"Aerodynamic", "Zebra Song", "Veridis Quo"}
	for i, s := range album.Song {
		if s.Track != wantTracks[i] || s.Title != wantTitles[i] || s.Duration < 4 || s.BitRate <= 0 {
			fatalf("song[%d] mismatch: got track=%d title=%q dur=%d br=%d", i, s.Track, s.Title, s.Duration, s.BitRate)
		}
	}

	// Search3 for "Daft Punk" (with space, different from folder name "DaftPunk"!)
	sr3, err := client.Search3("Daft Punk", nil)
	if err != nil || len(sr3.Artist) == 0 || len(sr3.Album) == 0 || len(sr3.Song) != 3 {
		fatalf("Search3('Daft Punk') failed: err=%v artists=%d albums=%d songs=%d", err, len(sr3.Artist), len(sr3.Album), len(sr3.Song))
	}

	// GetCoverArt on track 11 (embedded MP3 APIC JPEG)
	img, err := client.GetCoverArt(album.Song[2].CoverArt, nil)
	if err != nil || img == nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		fatalf("GetCoverArt decoded image mismatch: err=%v img=%v", err, img)
	}

	// Stream track 1 via go-subsonic Stream()
	rc, err := client.Stream(album.Song[0].ID, nil)
	if err != nil {
		fatalf("Stream failed: %v", err)
	}
	var buf bytes.Buffer
	n, _ := buf.ReadFrom(rc)
	_ = rc.Close()
	if n < 1024 {
		fatalf("Stream returned too few bytes: %d", n)
	}

	// Directory navigation, Genres, ScanStatus, User, PlayQueue
	if dir, err := client.GetMusicDirectory("1"); err != nil || len(dir.Child) == 0 {
		fatalf("GetMusicDirectory('1') failed: err=%v", err)
	}
	if genres, err := client.GetGenres(); err != nil || len(genres) == 0 {
		fatalf("GetGenres failed: err=%v", err)
	}
	if _, err := client.GetScanStatus(); err != nil {
		fatalf("GetScanStatus failed: %v", err)
	}
	if u, err := client.GetUser("silo"); err != nil || !u.StreamRole {
		fatalf("GetUser failed: err=%v user=%+v", err, u)
	}
	if _, err := client.GetPlayQueue(); err != nil {
		fatalf("GetPlayQueue failed: %v", err)
	}

	fmt.Println("  [OK] supersonic-app/go-subsonic real client passed all 15 protocol assertions!")
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FATAL: "+format+"\n", args...)
	os.Exit(1)
}
