package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var Cache = &CacheFiles{Items: make(CacheMap)}

func init() {
	SETTINGS.SetParsed("base", "/files", "set the basedir", BasePathParser)
	SETTINGS.Set("host", "0.0.0.0:8000", "enter host with port")
	SETTINGS.Set("cors", "not-set", "Domains whitelisted under cors")
	SETTINGS.Set("readonly", "false", "Run in read-only mode (true/false)")
	SETTINGS.Set("apikey", "not-set", "Optional API key required for upload/delete")
	SETTINGS.SetInt("sync", 600, "Pause between directory cache syncs, in seconds")
}

func newRouter() *http.ServeMux {
	mux := http.NewServeMux()

	// REST API (no /v1)
	mux.HandleFunc("/health", healthRest)
	mux.HandleFunc("/api/health", healthRest)
	mux.HandleFunc("/api/files/group", listGroupedRest)
	mux.HandleFunc("/api/files", listRest)

	mux.HandleFunc("/list/group/", listGroupedRest)
	mux.HandleFunc("/list/", listRest)
	mux.HandleFunc("/detail/", detailRest)
	mux.HandleFunc("/content/", contentRest)
	mux.HandleFunc("/upload/", uploadRest)
	mux.HandleFunc("/delete/", deleteRest)
	mux.HandleFunc("/cycle/", cycleRest)

	// Legacy HTML views & original Vue frontend
	mux.HandleFunc("/legacy/", func(w http.ResponseWriter, r *http.Request) {
		setHeader(w)
		http.ServeFile(w, r, "index.html")
	})
	mux.HandleFunc("/items", itemsView)
	mux.HandleFunc("/view/", viewView)
	mux.HandleFunc("/video/", videoView)
	mux.HandleFunc("/add/", addView)

	// Embedded Web Frontend
	mux.Handle("/", webHandler())

	return mux
}

func main() {
	SETTINGS.Parse()

	fmt.Println("Start server:", SETTINGS.Get("host"))
	fmt.Println("File path:", SETTINGS.Get("base"))
	fmt.Println("Sync pause, seconds:", SETTINGS.GetInt("sync"))
	if SETTINGS.Get("readonly") == "true" {
		fmt.Println("Mode: read-only")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go syncFiles(ctx, SETTINGS.Get("base"))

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

	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
