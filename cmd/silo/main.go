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

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/server"
	"github.com/Attumm/silo/internal/storage"
	"github.com/Attumm/silo/internal/syncer"
)

func main() {
	showVersion := flag.Bool("version", false, "Print silo version and exit")
	cfg := config.NewDefault()
	cfg.Parse()
	if *showVersion {
		fmt.Println(config.VersionBanner())
		return
	}
	if cfg.Get("enrich") == "true" {
		n, err := syncer.EnrichLocalArchive(context.Background(), cfg.Get("base"))
		if err != nil {
			log.Fatalf("enrich failed: %v", err)
		}
		fmt.Printf("Enriched %d media file(s) in %s\n", n, cfg.Get("base"))
		return
	}

	cat := catalog.NewCacheFiles()
	store := storage.New(cfg, cat)
	syn := syncer.New(cfg, cat, store)
	srv := server.New(cfg, cat, store)

	fmt.Println("Start server:", cfg.Get("host"), "(silo v"+config.Version()+")")
	fmt.Println("Backend:", cfg.Get("backend"))
	if cfg.Get("backend") == "local" {
		fmt.Println("File path:", cfg.Get("base"))
	} else {
		fmt.Println("S3 endpoint:", cfg.Get("s3-endpoint"), "bucket:", cfg.Get("s3-bucket"))
	}
	fmt.Println("Sync pause, seconds:", cfg.GetInt("sync"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go syn.Run(ctx)
	go srv.DLNA.StartSSDP(ctx)

	httpSrv := &http.Server{
		Addr:              cfg.Get("host"),
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("server shutdown error: %v", err)
		}
	}()

	certFile := cfg.Get("tls-cert")
	keyFile := cfg.Get("tls-key")
	var err error
	if certFile != "" && certFile != "not-set" && keyFile != "" && keyFile != "not-set" {
		fmt.Println("TLS enabled:", certFile)
		err = httpSrv.ListenAndServeTLS(certFile, keyFile)
	} else {
		err = httpSrv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
