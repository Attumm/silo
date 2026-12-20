package config

import (
	"flag"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/Attumm/silo/internal/pathutil"
)

type Settings struct {
	mu         sync.RWMutex
	msg        map[string]string
	VarString  map[string]string
	VarInt     map[string]int
	Parsers    map[string]func(string) string
	ParsersInt map[string]func(int) int
}

func NewEmpty() *Settings {
	return &Settings{
		msg:        make(map[string]string),
		VarString:  make(map[string]string),
		VarInt:     make(map[string]int),
		Parsers:    make(map[string]func(string) string),
		ParsersInt: make(map[string]func(int) int),
	}
}

func NewDefault() *Settings {
	s := NewEmpty()
	s.SetParsed("base", "/files", "set the basedir", pathutil.BasePathParser)
	s.Set("host", "0.0.0.0:8000", "enter host with port")
	s.Set("cors", "not-set", "Domains whitelisted under cors")
	s.Set("readonly", "false", "Run in read-only mode (true/false)")
	s.Set("inbox", "false", "Enable write-only /inbox/ dropbox even in read-only mode (true/false)")
	s.Set("remux", "false", "Enable opt-in ffmpeg /remux/ container remuxing (true/false)")
	s.Set("apikey", "not-set", "Optional API key required for upload/delete")
	s.SetInt("sync", 600, "Pause between directory cache syncs, in seconds")

	// Storage backend & S3 + Read-Through Cache Layer settings
	s.Set("backend", "local", "Storage backend: local or s3")
	s.Set("s3-endpoint", "not-set", "S3 endpoint URL (e.g. https://s3.amazonaws.com or http://peer:8000/s3)")
	s.Set("s3-bucket", "", "S3 bucket name")
	s.Set("s3-region", "us-east-1", "S3 region")
	s.Set("s3-access-key", "not-set", "S3 access key ID")
	s.Set("s3-secret-key", "not-set", "S3 secret access key")
	s.Set("s3-prefix", "", "Optional key prefix inside S3 bucket")
	s.Set("s3-cache-dir", "not-set", "Optional local directory for Layer-2 read-through S3 object caching")
	s.SetInt("s3-cache-max-mb", 256, "Max object size in MB to store in Layer-2 read-through disk cache")

	// Opt-in Protocol Surfaces & Native TLS settings (disabled by default to minimize attack surface)
	s.Set("external-url", "not-set", "Optional external base URL advertised in DLNA/playlists (e.g. http://192.168.1.50:8000)")
	s.Set("probe", "false", "Opt-in: probe local media with ffprobe/ffmpeg during sync to write .meta.json + .cover.jpg (true/false)")
	s.Set("enrich", "false", "One-shot CLI: enrich local media sidecars with ffprobe/ffmpeg and exit (true/false)")
	s.Set("dlna", "false", "Enable DLNA/UPnP MediaServer & SSDP LAN discovery for Smart TVs (true/false)")
	s.Set("dlna-name", "not-set", "Friendly name shown on Smart TVs and UPnP/DLNA players")
	s.Set("subsonic", "false", "Enable OpenSubsonic /rest/* music server API (true/false)")
	s.Set("webdav", "false", "Enable read-only /webdav/ virtual mount (true/false)")
	s.Set("s3-api", "false", "Enable outbound /s3/ S3-compatible endpoint (true/false)")
	s.Set("webui", "true", "Enable embedded browser Web UI routes (true/false)")
	s.Set("rss", "true", "Enable Podcast & Media RSS 2.0 feed /list/rss/ (true/false)")
	s.Set("opds", "true", "Enable OPDS 1.2 e-book catalog /list/opds/ (true/false)")
	s.Set("tls-cert", "not-set", "Path to TLS certificate PEM file")
	s.Set("tls-key", "not-set", "Path to TLS private key PEM file")
	return s
}

func (s *Settings) Set(flagName, defaultVar, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msg[flagName] = message
	s.VarString[flagName] = defaultVar
}

func (s *Settings) SetString(flagName, defaultVar, message string) {
	s.Set(flagName, defaultVar, message)
}

func (s *Settings) SetInt(flagName string, defaultVar int, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msg[flagName] = message
	s.VarInt[flagName] = defaultVar
}

func (s *Settings) SetParsed(flagName, defaultVar, message string, parserFunc func(string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msg[flagName] = message
	s.VarString[flagName] = defaultVar
	s.Parsers[flagName] = parserFunc
}

func (s *Settings) SetParsedInt(flagName, defaultVar, message string, parserFunc func(int) int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msg[flagName] = message
	s.VarString[flagName] = defaultVar
	s.ParsersInt[flagName] = parserFunc
}

func (s *Settings) PutString(flagName, val string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.VarString[flagName] = val
}

func (s *Settings) PutInt(flagName string, val int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.VarInt[flagName] = val
}

func (s *Settings) Get(flagName string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.VarString[flagName]
}

func (s *Settings) GetInt(flagName string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.VarInt[flagName]
}

func (s *Settings) HandleCMDLineInput() {
	s.mu.Lock()
	parsedString := make(map[string]*string)
	for key, val := range s.VarString {
		newV := flag.String(key, val, s.msg[key])
		parsedString[key] = newV
	}
	parsedInt := make(map[string]*int)
	for key, val := range s.VarInt {
		newV := flag.Int(key, val, s.msg[key])
		parsedInt[key] = newV
	}
	s.mu.Unlock()

	flag.Parse()

	s.mu.Lock()
	defer s.mu.Unlock()
	for key, val := range parsedString {
		if parseFunc, found := s.Parsers[key]; found {
			s.VarString[key] = parseFunc(*val)
		} else {
			s.VarString[key] = *val
		}
	}
	for key, val := range parsedInt {
		if parseFunc, found := s.ParsersInt[key]; found {
			s.VarInt[key] = parseFunc(*val)
		} else {
			s.VarInt[key] = *val
		}
	}
}

func (s *Settings) HandleFlagSet(fs *flag.FlagSet, args []string) error {
	s.mu.Lock()
	parsedString := make(map[string]*string)
	for key, val := range s.VarString {
		newV := fs.String(key, val, s.msg[key])
		parsedString[key] = newV
	}
	parsedInt := make(map[string]*int)
	for key, val := range s.VarInt {
		newV := fs.Int(key, val, s.msg[key])
		parsedInt[key] = newV
	}
	s.mu.Unlock()

	if err := fs.Parse(args); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for key, val := range parsedString {
		if parseFunc, found := s.Parsers[key]; found {
			s.VarString[key] = parseFunc(*val)
		} else {
			s.VarString[key] = *val
		}
	}
	for key, val := range parsedInt {
		if parseFunc, found := s.ParsersInt[key]; found {
			s.VarInt[key] = parseFunc(*val)
		} else {
			s.VarInt[key] = *val
		}
	}
	return nil
}

func (s *Settings) HandleOSInput() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.VarString {
		varEnv, found := os.LookupEnv(key)
		if found {
			s.VarString[key] = varEnv
		}
	}
	for key := range s.VarInt {
		varEnv, found := os.LookupEnv(key)
		if found {
			if num, err := strconv.Atoi(varEnv); err == nil {
				s.VarInt[key] = num
			}
		}
	}
}

func (s *Settings) Parse() {
	s.HandleOSInput()
	s.HandleCMDLineInput()
}

func (s *Settings) ConfiguredExternalURL() string {
	ext := strings.TrimSpace(s.Get("external-url"))
	if ext == "" || ext == "not-set" {
		return ""
	}
	return strings.TrimRight(ext, "/")
}

func (s *Settings) BaseExternalURL(r *http.Request) string {
	if ext := s.ConfiguredExternalURL(); ext != "" {
		return ext
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if fwdHost := r.Header.Get("X-Forwarded-Host"); fwdHost != "" {
		host = fwdHost
	}
	if host == "" {
		host = s.Get("host")
	}
	return scheme + "://" + host
}

func (s *Settings) ListenPort() string {
	_, port, err := net.SplitHostPort(s.Get("host"))
	if err != nil || port == "" {
		return "8000"
	}
	return port
}

func HasFFmpeg() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

func HasFFprobe() bool {
	_, err := exec.LookPath("ffprobe")
	return err == nil
}
