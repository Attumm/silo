package syncer

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/storage"
)

// Syncer is the ONLY component in silo permitted to walk Storage or publish
// new immutable Snapshots into catalog.CacheFiles.
type Syncer struct {
	cfg     *config.Settings
	cat     *catalog.CacheFiles
	storeMu sync.RWMutex
	store   storage.Storage

	reqCh  chan chan struct{}
	tickCh chan time.Duration
	paused atomic.Bool
}

func New(cfg *config.Settings, cat *catalog.CacheFiles, store storage.Storage) *Syncer {
	return &Syncer{
		cfg:    cfg,
		cat:    cat,
		store:  store,
		reqCh:  make(chan chan struct{}, 1),
		tickCh: make(chan time.Duration, 1),
	}
}

func (s *Syncer) Storage() storage.Storage {
	s.storeMu.RLock()
	defer s.storeMu.RUnlock()
	if s.store != nil {
		return s.store
	}
	return storage.New(s.cfg, s.cat)
}

func (s *Syncer) SetStorage(store storage.Storage) {
	s.storeMu.Lock()
	s.store = store
	s.storeMu.Unlock()
}

func (s *Syncer) SetPaused(paused bool) {
	s.paused.Store(paused)
}

func (s *Syncer) IsPaused() bool {
	return s.paused.Load()
}

func (s *Syncer) SetInterval(d time.Duration) {
	if d <= 0 {
		return
	}
	select {
	case s.tickCh <- d:
	default:
		select {
		case <-s.tickCh:
		default:
		}
		select {
		case s.tickCh <- d:
		default:
		}
	}
}

// Trigger requests an immediate background sync pass on the running loop (used
// only by the local Desktop control plane when the user switches folders/flags).
func (s *Syncer) Trigger(waitTimeout time.Duration) bool {
	ack := make(chan struct{})
	select {
	case s.reqCh <- ack:
	default:
		return false
	}
	if waitTimeout <= 0 {
		return true
	}
	select {
	case <-ack:
		return true
	case <-time.After(waitTimeout):
		return false
	}
}

func (s *Syncer) Run(ctx context.Context) {
	interval := time.Duration(s.cfg.GetInt("sync")) * time.Second
	if interval <= 0 {
		interval = 600 * time.Second
	}

	if !s.paused.Load() {
		s.SyncOnce(ctx)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case newDur := <-s.tickCh:
			if newDur > 0 {
				ticker.Reset(newDur)
			}
		case ack := <-s.reqCh:
			if !s.paused.Load() {
				s.SyncOnce(ctx)
			}
			if ack != nil {
				close(ack)
			}
		case <-ticker.C:
			if !s.paused.Load() {
				s.SyncOnce(ctx)
			}
		}
	}
}

func (s *Syncer) SyncOnce(ctx context.Context) {
	start := time.Now()
	store := s.Storage()
	if s.cfg.Get("probe") == "true" && strings.EqualFold(s.cfg.Get("backend"), "local") {
		if n, err := EnrichLocalArchive(ctx, s.cfg.Get("base")); err == nil && n > 0 {
			fmt.Printf("enriched %d media sidecar(s)\n", n)
		}
	}

	fileChan, err := store.Walk(ctx)
	if err != nil {
		log.Printf("sync: walk error: %v", err)
		return
	}

	prevSnap := s.cat.Load()
	items := make(catalog.CacheMap)
	updateCache := false

	for file := range fileChan {
		filePath := file.RelativePath()
		cachedFile, found := prevSnap.Get(filePath)
		if !found || cachedFile.AbsPath != file.AbsPath || cachedFile.ModDate != file.ModDate || cachedFile.Size != file.Size || cachedFile.ETag != file.ETag || !reflect.DeepEqual(cachedFile.Meta, file.Meta) || !coverFileEqual(cachedFile.CoverFile, file.CoverFile) {
			updateCache = true
			if !file.IsDir && file.ContentType == "" {
				file.SetContentType()
			}
			items[filePath] = file
		} else {
			items[filePath] = cachedFile
		}
	}
	if checker, ok := store.(storage.WalkErrorChecker); ok {
		if walkErr := checker.LastWalkError(); walkErr != nil {
			log.Printf("sync: preserving existing Cache (%d items) due to upstream walk error: %v", len(prevSnap.Items), walkErr)
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	if updateCache || len(items) != len(prevSnap.Items) {
		fmt.Println("update items", updateCache, len(items), len(prevSnap.Items))
		s.cat.Update(items)
	}
	fmt.Println("ingestion took:", time.Since(start))
}

func coverFileEqual(a, b *catalog.File) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Name == b.Name && a.Size == b.Size && a.ModDate == b.ModDate && a.ETag == b.ETag && a.StorageKey == b.StorageKey
}
