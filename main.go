package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var Cache = newCacheFiles()

func init() {
	SETTINGS.SetParsed("base", "/files", "set the basedir", BasePathParser)
	SETTINGS.Set("host", "0.0.0.0:8000", "enter host with port")
	SETTINGS.Set("cors", "not-set", "Domains whitelisted under cors")
	SETTINGS.Set("readonly", "false", "Run in read-only mode (true/false)")
	SETTINGS.Set("inbox", "false", "Enable write-only /inbox/ dropbox even in read-only mode (true/false)")
	SETTINGS.Set("remux", "false", "Enable opt-in ffmpeg /remux/ container remuxing (true/false)")
	SETTINGS.Set("apikey", "not-set", "Optional API key required for upload/delete")
	SETTINGS.SetInt("sync", 600, "Pause between directory cache syncs, in seconds")

	// Storage backend & S3 + Read-Through Cache Layer settings
	SETTINGS.Set("backend", "local", "Storage backend: local or s3")
	SETTINGS.Set("s3-endpoint", "not-set", "S3 endpoint URL (e.g. https://s3.amazonaws.com or http://peer:8000/s3)")
	SETTINGS.Set("s3-bucket", "", "S3 bucket name")
	SETTINGS.Set("s3-region", "us-east-1", "S3 region")
	SETTINGS.Set("s3-access-key", "not-set", "S3 access key ID")
	SETTINGS.Set("s3-secret-key", "not-set", "S3 secret access key")
	SETTINGS.Set("s3-prefix", "", "Optional key prefix inside S3 bucket")
	SETTINGS.Set("s3-cache-dir", "not-set", "Optional local directory for Layer-2 read-through S3 object caching")
	SETTINGS.SetInt("s3-cache-max-mb", 256, "Max object size in MB to store in Layer-2 read-through disk cache")

	// Opt-in Protocol Surfaces & Native TLS settings (disabled by default to minimize attack surface)
	SETTINGS.Set("external-url", "not-set", "Optional external base URL advertised in DLNA/playlists (e.g. http://192.168.1.50:8000)")
	SETTINGS.Set("probe", "false", "Opt-in: probe local media with ffprobe/ffmpeg during sync to write .meta.json + .cover.jpg (true/false)")
	SETTINGS.Set("enrich", "false", "One-shot CLI: enrich local media sidecars with ffprobe/ffmpeg and exit (true/false)")
	SETTINGS.Set("dlna", "false", "Enable DLNA/UPnP MediaServer & SSDP LAN discovery for Smart TVs (true/false)")
	SETTINGS.Set("dlna-name", "not-set", "Friendly name shown on Smart TVs and UPnP/DLNA players")
	SETTINGS.Set("subsonic", "false", "Enable OpenSubsonic /rest/* music server API (true/false)")
	SETTINGS.Set("webdav", "false", "Enable read-only /webdav/ virtual mount (true/false)")
	SETTINGS.Set("s3-api", "false", "Enable outbound /s3/ S3-compatible endpoint (true/false)")
	SETTINGS.Set("tls-cert", "not-set", "Path to TLS certificate PEM file")
	SETTINGS.Set("tls-key", "not-set", "Path to TLS private key PEM file")
}

func newRouter() *http.ServeMux {
	mux := http.NewServeMux()

	// Core Collection & Protocol Views (all powered by handleParameters over Cache)
	mux.HandleFunc("/list/group/", listGroupedRest)
	mux.HandleFunc("/list/m3u/", listM3URest)
	mux.HandleFunc("/list/xspf/", listXSPFRest)
	mux.HandleFunc("/list/rss/", listRSSRest)
	mux.HandleFunc("/list/opds/", listOPDSRest)
	mux.HandleFunc("/list/", listRest)

	// Per-Item Views (all resolved via Cache.Get)
	mux.HandleFunc("/detail/", detailRest)
	mux.HandleFunc("/content/", contentRest)
	mux.HandleFunc("/delete/", deleteRest)
	mux.HandleFunc("/vlc/", singleVLCView)
	mux.HandleFunc("/vtt/", vttRest)
	mux.HandleFunc("/remux/", remuxRest)

	// Upload, Inbox, Cycle & Health
	mux.HandleFunc("/upload/", uploadRest)
	mux.HandleFunc("/inbox/", inboxRest)
	mux.HandleFunc("/cycle/", cycleRest)
	mux.HandleFunc("/health", healthRest)
	mux.HandleFunc("/api/health", healthRest)
	mux.HandleFunc("/api/files/group", listGroupedRest)
	mux.HandleFunc("/api/files", listRest)

	// WebDAV, Outbound S3, DLNA/UPnP (Smart TVs), and OpenSubsonic (/rest/*)
	mux.HandleFunc("/webdav/", webdavHandler)
	mux.HandleFunc("/webdav", webdavHandler)
	mux.HandleFunc("/s3/", s3APIHandler)
	mux.HandleFunc("/s3", s3APIHandler)
	mux.HandleFunc("/dlna/", dlnaHandler)
	mux.HandleFunc("/dlna", dlnaHandler)
	mux.HandleFunc("/rest/", subsonicHandler)
	mux.HandleFunc("/rest", subsonicHandler)

	// HTML Autoindex & Legacy Views
	mux.HandleFunc("/legacy/", func(w http.ResponseWriter, r *http.Request) {
		setHeader(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(legacyIndexHTML)
	})
	mux.HandleFunc("/items", itemsView)
	mux.HandleFunc("/view/", viewView)
	mux.HandleFunc("/video/", videoView)
	mux.HandleFunc("/add/", addView)

	// Zero-npm Embedded Web UI
	mux.Handle("/", webHandler())

	return mux
}

func main() {
	if isDesktopBuild() && len(os.Args) > 1 {
		cleaned := make([]string, 0, len(os.Args))
		cleaned = append(cleaned, os.Args[0])
		for _, a := range os.Args[1:] {
			if len(a) >= 5 && a[:5] == "-psn_" {
				continue
			}
			cleaned = append(cleaned, a)
		}
		os.Args = cleaned
	}
	showVersion := flag.Bool("version", false, "Print silo version and exit")
	SETTINGS.Parse()
	if *showVersion {
		fmt.Println(VersionBanner())
		return
	}
	if isDesktopBuild() {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		prepareDesktopInitialSettings()
		go syncFiles(ctx)
		if err := runDesktopApp(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}
	if SETTINGS.Get("enrich") == "true" {
		n, err := enrichLocalArchive(context.Background(), SETTINGS.Get("base"))
		if err != nil {
			log.Fatalf("enrich failed: %v", err)
		}
		fmt.Printf("Enriched %d media file(s) in %s\n", n, SETTINGS.Get("base"))
		return
	}
	ActiveStorage = initStorage()

	fmt.Println("Start server:", SETTINGS.Get("host"), "(silo v"+Version()+")")
	fmt.Println("Backend:", SETTINGS.Get("backend"))
	if SETTINGS.Get("backend") == "local" {
		fmt.Println("File path:", SETTINGS.Get("base"))
	} else {
		fmt.Println("S3 endpoint:", SETTINGS.Get("s3-endpoint"), "bucket:", SETTINGS.Get("s3-bucket"))
	}
	fmt.Println("Sync pause, seconds:", SETTINGS.GetInt("sync"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go syncFiles(ctx)
	go startDLNASSDP(ctx)

	srv := &http.Server{
		Addr:              SETTINGS.Get("host"),
		Handler:           newRouter(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("server shutdown error: %v", err)
		}
	}()

	certFile := SETTINGS.Get("tls-cert")
	keyFile := SETTINGS.Get("tls-key")
	var err error
	if certFile != "" && certFile != "not-set" && keyFile != "" && keyFile != "not-set" {
		fmt.Println("TLS enabled:", certFile)
		err = srv.ListenAndServeTLS(certFile, keyFile)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
