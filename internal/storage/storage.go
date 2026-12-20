package storage

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
)

type Storage interface {
	Walk(ctx context.Context) (<-chan *catalog.File, error)
	Open(ctx context.Context, f *catalog.File) (io.ReadSeekCloser, error)
	// Put stores r, replacing any existing object; Create fails with
	// os.ErrExist instead of replacing one.
	Put(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error)
	Create(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error)
	Delete(ctx context.Context, f *catalog.File) error
}

// WalkErrorChecker is optionally implemented by storage backends whose Walk streams
// asynchronously over a network (e.g. S3Storage), allowing Syncer.SyncOnce to abort
// Cache replacement if an upstream error occurred mid-walk.
type WalkErrorChecker interface {
	LastWalkError() error
}

// uploadTempPrefix marks in-flight local uploads; Walk never indexes them.
const uploadTempPrefix = ".silo-upload-"

// New constructs the configured Storage backend (LocalStorage or S3Storage)
// without mutating any package-level globals.
func New(cfg *config.Settings, cat catalog.Reader) Storage {
	if strings.EqualFold(cfg.Get("backend"), "s3") {
		return &S3Storage{
			Endpoint:   strings.TrimRight(cfg.Get("s3-endpoint"), "/"),
			Bucket:     strings.Trim(cfg.Get("s3-bucket"), "/"),
			Region:     cfg.Get("s3-region"),
			AccessKey:  cfg.Get("s3-access-key"),
			SecretKey:  cfg.Get("s3-secret-key"),
			Prefix:     strings.Trim(cfg.Get("s3-prefix"), "/"),
			CacheDir:   cfg.Get("s3-cache-dir"),
			CacheMaxMB: int64(cfg.GetInt("s3-cache-max-mb")),
			Client:     &http.Client{Timeout: 0},
			Catalog:    cat,
		}
	}
	return &LocalStorage{Base: cfg.Get("base"), Cfg: cfg}
}
