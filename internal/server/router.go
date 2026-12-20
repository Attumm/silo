package server

import (
	"net/http"
	"strconv"
	"sync"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/protocol/dlna"
	"github.com/Attumm/silo/internal/protocol/s3api"
	"github.com/Attumm/silo/internal/protocol/subsonic"
	"github.com/Attumm/silo/internal/protocol/webdav"
	"github.com/Attumm/silo/internal/storage"
	"github.com/Attumm/silo/web"
)

type Server struct {
	Cfg      *config.Settings
	Cat      catalog.Reader
	storeMu  sync.RWMutex
	store    storage.Storage
	remuxSem chan struct{}

	DLNA     *dlna.Service
	Subsonic *subsonic.Service
	WebDAV   *webdav.Service
	S3API    *s3api.Service
	Mux      *http.ServeMux
}

func New(cfg *config.Settings, cat catalog.Reader, store storage.Storage) *Server {
	s := &Server{
		Cfg:      cfg,
		Cat:      cat,
		store:    store,
		remuxSem: make(chan struct{}, 4),
	}
	s.DLNA = dlna.New(cfg, cat, s.SetHeader)
	s.Subsonic = subsonic.New(cfg, cat, s.SetHeader, s.ServeFileFromStorage)
	s.WebDAV = webdav.New(cfg, cat, s.SetHeader, s.ServeFileFromStorage)
	s.S3API = s3api.New(cfg, cat, s.Store, s.SetHeader, s.ServeFileFromStorage, ErrorResponse)
	s.Mux = s.buildMux()
	return s
}

func (s *Server) Store() storage.Storage {
	s.storeMu.RLock()
	defer s.storeMu.RUnlock()
	if s.store != nil {
		return s.store
	}
	return storage.New(s.Cfg, s.Cat)
}

func (s *Server) SetStorage(store storage.Storage) {
	s.storeMu.Lock()
	s.store = store
	s.storeMu.Unlock()
}

func (s *Server) SetHeader(w http.ResponseWriter) {
	cors := s.Cfg.Get("cors")
	if cors != "" && cors != "not-set" {
		w.Header().Set("Access-Control-Allow-Origin", cors)
	}
	w.Header().Set("Last-Update", strconv.Itoa(s.Cat.LastCycleSec()))
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Mux.ServeHTTP(w, r)
}

func (s *Server) buildMux() *http.ServeMux {
	mux := http.NewServeMux()

	// Core Collection & Protocol Views (all powered by handleParameters over Snapshot)
	mux.HandleFunc("/list/group/", s.listGroupedRest)
	mux.HandleFunc("/list/m3u/", s.listM3URest)
	mux.HandleFunc("/list/xspf/", s.listXSPFRest)
	mux.HandleFunc("/list/rss/", s.listRSSRest)
	mux.HandleFunc("/list/opds/", s.listOPDSRest)
	mux.HandleFunc("/list/", s.listRest)

	// Per-Item Views (all resolved via Cat.Get)
	mux.HandleFunc("/detail/", s.detailRest)
	mux.HandleFunc("/content/", s.contentRest)
	mux.HandleFunc("/delete/", s.deleteRest)
	mux.HandleFunc("/vlc/", s.singleVLCView)
	mux.HandleFunc("/vtt/", s.vttRest)
	mux.HandleFunc("/remux/", s.remuxRest)

	// Upload, Inbox, Cycle & Health
	mux.HandleFunc("/upload/", s.uploadRest)
	mux.HandleFunc("/inbox/", s.inboxRest)
	mux.HandleFunc("/cycle/", s.cycleRest)
	mux.HandleFunc("/health", s.healthRest)
	mux.HandleFunc("/api/health", s.healthRest)
	mux.HandleFunc("/api/files/group", s.listGroupedRest)
	mux.HandleFunc("/api/files", s.listRest)

	// WebDAV, Outbound S3, DLNA/UPnP (Smart TVs), and OpenSubsonic (/rest/*)
	mux.HandleFunc("/webdav/", s.WebDAV.Handler)
	mux.HandleFunc("/webdav", s.WebDAV.Handler)
	mux.HandleFunc("/s3/", s.S3API.Handler)
	mux.HandleFunc("/s3", s.S3API.Handler)
	mux.HandleFunc("/dlna/", s.DLNA.Handler)
	mux.HandleFunc("/dlna", s.DLNA.Handler)
	mux.HandleFunc("/rest/", s.Subsonic.Handler)
	mux.HandleFunc("/rest", s.Subsonic.Handler)

	// HTML Autoindex & Legacy Views
	mux.HandleFunc("/legacy/", func(w http.ResponseWriter, r *http.Request) {
		if s.Cfg.Get("webui") == "false" {
			ErrorResponse(w, "Web UI is disabled", http.StatusNotFound)
			return
		}
		s.SetHeader(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(web.LegacyIndexHTML)
	})
	mux.HandleFunc("/items", s.itemsView)
	mux.HandleFunc("/view/", s.viewView)
	mux.HandleFunc("/video/", s.videoView)
	mux.HandleFunc("/add/", s.addView)

	// Zero-npm Embedded Web UI (PublicUIFS omits DesktopUIFS cleanly)
	mux.Handle("/", s.webHandler())

	return mux
}
