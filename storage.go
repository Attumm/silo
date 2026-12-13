package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const shadowSuffix = ".meta.json"

type Storage interface {
	Walk(ctx context.Context) (<-chan *File, error)
	Open(ctx context.Context, f *File) (io.ReadSeekCloser, error)
	// Put stores r, replacing any existing object; Create fails with
	// os.ErrExist instead of replacing one.
	Put(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error)
	Create(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error)
	Delete(ctx context.Context, f *File) error
}

// WalkErrorChecker is optionally implemented by storage backends whose Walk streams
// asynchronously over a network (e.g. S3Storage), allowing syncOnce to abort Cache
// replacement if an upstream error occurred mid-walk.
type WalkErrorChecker interface {
	LastWalkError() error
}

// uploadTempPrefix marks in-flight local uploads; Walk never indexes them.
const uploadTempPrefix = ".silo-upload-"

func isSidecarName(name string) bool {
	return strings.HasSuffix(name, shadowSuffix) || strings.HasSuffix(name, coverSidecarSuffix)
}

// ActiveStorage is set once in main (or by tests); use activeStorage() to read it.
var (
	ActiveStorage Storage
	storageMu     sync.Mutex
)

func activeStorage() Storage {
	storageMu.Lock()
	defer storageMu.Unlock()
	if ActiveStorage == nil {
		ActiveStorage = initStorage()
	}
	return ActiveStorage
}

func setActiveStorage(s Storage) {
	storageMu.Lock()
	ActiveStorage = s
	storageMu.Unlock()
}

func initStorage() Storage {
	if strings.EqualFold(SETTINGS.Get("backend"), "s3") {
		return &S3Storage{
			Endpoint:   strings.TrimRight(SETTINGS.Get("s3-endpoint"), "/"),
			Bucket:     strings.Trim(SETTINGS.Get("s3-bucket"), "/"),
			Region:     SETTINGS.Get("s3-region"),
			AccessKey:  SETTINGS.Get("s3-access-key"),
			SecretKey:  SETTINGS.Get("s3-secret-key"),
			Prefix:     strings.Trim(SETTINGS.Get("s3-prefix"), "/"),
			CacheDir:   SETTINGS.Get("s3-cache-dir"),
			CacheMaxMB: int64(SETTINGS.GetInt("s3-cache-max-mb")),
			Client:     &http.Client{Timeout: 0},
		}
	}
	return &LocalStorage{Base: SETTINGS.Get("base")}
}

// ============================================================================
// LocalStorage (Filesystem + Shadow Metadata Sidecars)
// ============================================================================

type LocalStorage struct {
	Base string
}

func (ls *LocalStorage) basePath() string {
	if ls.Base != "" {
		return ls.Base
	}
	return SETTINGS.Get("base")
}

func (ls *LocalStorage) Walk(ctx context.Context) (<-chan *File, error) {
	ch := make(chan *File, 100)
	base := ls.basePath()
	absBase, err := filepath.Abs(base)
	if err != nil {
		close(ch)
		return ch, err
	}
	go func() {
		defer close(ch)
		ls.walkDir(ctx, absBase, absBase, ch)
	}()
	return ch, nil
}

func (ls *LocalStorage) walkDir(ctx context.Context, absBase, current string, ch chan<- *File) {
	select {
	case <-ctx.Done():
		return
	default:
	}

	entries, err := os.ReadDir(current)
	if err != nil {
		log.Printf("sync: unable to read dir %q: %v", current, err)
		return
	}

	relDirOS, err := filepath.Rel(absBase, current)
	if err != nil || relDirOS == "." {
		relDirOS = ""
	}
	relSlash := "/"
	if relDirOS != "" {
		relSlash = "/" + strings.Trim(filepath.ToSlash(relDirOS), "/") + "/"
	}

	coverEntries := make(map[string]fs.DirEntry)
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), coverSidecarSuffix) {
			coverEntries[strings.TrimSuffix(entry.Name(), coverSidecarSuffix)] = entry
		}
	}

	for _, entry := range entries {
		if isSidecarName(entry.Name()) || strings.HasPrefix(entry.Name(), uploadTempPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		f := &File{
			Name:    entry.Name(),
			ModDate: info.ModTime().Unix(),
			Size:    info.Size(),
			AbsPath: current,
			RelPath: relSlash,
			IsDir:   entry.IsDir(),
		}
		if !entry.IsDir() {
			metaPath := filepath.Join(current, entry.Name()+shadowSuffix)
			if raw, err := os.ReadFile(metaPath); err == nil {
				var m ShadowMeta
				if json.Unmarshal(raw, &m) == nil {
					f.Meta = &m
				}
			}
			if ce, ok := coverEntries[entry.Name()]; ok {
				if cInfo, err := ce.Info(); err == nil && !cInfo.IsDir() {
					f.CoverFile = &File{
						Name:        ce.Name(),
						Size:        cInfo.Size(),
						AbsPath:     current,
						RelPath:     relSlash,
						ContentType: "image/jpeg",
						ModDate:     cInfo.ModTime().Unix(),
					}
				}
			}
		}
		ch <- f
		if entry.IsDir() {
			ls.walkDir(ctx, absBase, filepath.Join(current, entry.Name()), ch)
		}
	}
}

func (ls *LocalStorage) Open(_ context.Context, f *File) (io.ReadSeekCloser, error) {
	return os.Open(f.fullPath())
}

func (ls *LocalStorage) Put(_ context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return ls.store(dirs, filename, r, true)
}

func (ls *LocalStorage) Create(_ context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return ls.store(dirs, filename, r, false)
}

// store writes r to a temp file next to the target and only then moves it
// into place, so a failed upload never truncates an existing file.
func (ls *LocalStorage) store(dirs []string, filename string, r io.Reader, overwrite bool) (string, []string, error) {
	base := ls.basePath()
	fp, err := safeJoinBase(base, dirs, filename)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		return "", nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(fp), uploadTempPrefix+"*")
	if err != nil {
		return "", nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		return "", nil, err
	}
	_ = os.Chmod(tmpName, 0o644)
	if overwrite {
		err = os.Rename(tmpName, fp)
	} else {
		err = os.Link(tmpName, fp) // fails with ErrExist instead of replacing
	}
	if err != nil {
		return "", nil, err
	}
	absBase, _ := filepath.Abs(base)
	relOS, _ := filepath.Rel(absBase, fp)
	relSlash := "/" + strings.TrimLeft(filepath.ToSlash(relOS), "/")
	dirParts := removeEmpty(strings.Split(path.Dir(relSlash), "/"))
	return relSlash, dirParts, nil
}

func (ls *LocalStorage) Delete(_ context.Context, f *File) error {
	_ = os.Remove(f.fullPath() + shadowSuffix)
	_ = os.Remove(f.fullPath() + coverSidecarSuffix)
	return os.Remove(f.fullPath())
}

// ============================================================================
// S3Storage (Inbound S3 -> Layer 1 Memory Cache + Layer 2 Read-Through Disk Cache)
// Zero external dependencies (pure stdlib HTTP + XML + AWS Signature V4)
// ============================================================================

type S3Storage struct {
	Endpoint    string
	Bucket      string
	Region      string
	AccessKey   string
	SecretKey   string
	Prefix      string
	CacheDir    string
	CacheMaxMB  int64
	Client      *http.Client
	walkErrMu   sync.Mutex
	lastWalkErr error
}

func (s3s *S3Storage) setWalkErr(err error) {
	s3s.walkErrMu.Lock()
	s3s.lastWalkErr = err
	s3s.walkErrMu.Unlock()
}

func (s3s *S3Storage) LastWalkError() error {
	s3s.walkErrMu.Lock()
	defer s3s.walkErrMu.Unlock()
	return s3s.lastWalkErr
}

type s3ListBucketResult struct {
	IsTruncated           bool       `xml:"IsTruncated"`
	NextContinuationToken string     `xml:"NextContinuationToken"`
	Contents              []s3Object `xml:"Contents"`
}

type s3Object struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
}

func (s3s *S3Storage) objectURL(key string, query url.Values) string {
	var b strings.Builder
	b.WriteString(s3s.Endpoint)
	if s3s.Bucket != "" {
		b.WriteByte('/')
		b.WriteString(awsEscape(s3s.Bucket))
	}
	if key != "" {
		for _, seg := range strings.Split(strings.TrimLeft(key, "/"), "/") {
			b.WriteByte('/')
			b.WriteString(awsEscape(seg))
		}
	} else if s3s.Bucket == "" {
		b.WriteByte('/')
	}
	if len(query) > 0 {
		b.WriteByte('?')
		b.WriteString(query.Encode())
	}
	return b.String()
}

func (s3s *S3Storage) signRequest(req *http.Request, payloadHash string) {
	if s3s.AccessKey == "" || s3s.AccessKey == "not-set" || s3s.SecretKey == "" || s3s.SecretKey == "not-set" {
		return
	}
	region := s3s.Region
	if region == "" || region == "not-set" {
		region = "us-east-1"
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	if payloadHash == "" {
		payloadHash = "UNSIGNED-PAYLOAD"
	}
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	host := req.URL.Host
	canonicalURI := awsEncodePath(req.URL.Path)
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	// Canonical query string (sorted by key)
	q := req.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	qParts := make([]string, 0, len(keys))
	for _, k := range keys {
		vals := q[k]
		sort.Strings(vals)
		for _, v := range vals {
			qParts = append(qParts, awsEscape(k)+"="+awsEscape(v))
		}
	}
	canonicalQuery := strings.Join(qParts, "&")

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", host, payloadHash, amzDate)
	canonicalReq := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	credScope := dateStamp + "/" + region + "/s3/aws4_request"
	reqHash := sha256Hex([]byte(canonicalReq))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credScope,
		reqHash,
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s3s.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s3s.AccessKey, credScope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authHeader)
}

// awsEscape implements strict RFC 3986 percent-encoding required by AWS Signature V4
// (only unreserved characters A-Z, a-z, 0-9, '-', '_', '.', '~' are left unescaped).
func awsEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func awsEncodePath(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i] = awsEscape(seg)
	}
	out := strings.Join(segs, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	return out
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s3s *S3Storage) Walk(ctx context.Context) (<-chan *File, error) {
	ch := make(chan *File, 100)
	s3s.setWalkErr(nil)
	if s3s.Endpoint == "" || s3s.Endpoint == "not-set" {
		err := errors.New("s3-endpoint not configured")
		s3s.setWalkErr(err)
		close(ch)
		return ch, err
	}
	go func() {
		defer close(ch)
		s3s.walkBucket(ctx, ch)
	}()
	return ch, nil
}

func (s3s *S3Storage) walkBucket(ctx context.Context, ch chan<- *File) {
	var objs []s3Object
	shadowKeys := make(map[string]s3Object)
	coverKeys := make(map[string]s3Object)
	token := ""

	for {
		q := url.Values{}
		q.Set("list-type", "2")
		if s3s.Prefix != "" {
			q.Set("prefix", s3s.Prefix+"/")
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s3s.objectURL("", q), nil)
		if err != nil {
			s3s.setWalkErr(err)
			log.Printf("s3 sync: request error: %v", err)
			return
		}
		s3s.signRequest(req, "")
		resp, err := s3s.Client.Do(req)
		if err != nil {
			s3s.setWalkErr(err)
			log.Printf("s3 sync: fetch error: %v", err)
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			s3s.setWalkErr(fmt.Errorf("s3 list status %d", resp.StatusCode))
			log.Printf("s3 sync: unexpected status %d: %s", resp.StatusCode, string(body))
			return
		}
		var parsed s3ListBucketResult
		if err := xml.Unmarshal(body, &parsed); err != nil {
			s3s.setWalkErr(err)
			log.Printf("s3 sync: xml parse error: %v", err)
			return
		}
		for _, o := range parsed.Contents {
			if strings.HasSuffix(o.Key, "/") {
				continue
			}
			if strings.HasSuffix(o.Key, shadowSuffix) {
				shadowKeys[strings.TrimSuffix(o.Key, shadowSuffix)] = o
				continue
			}
			if strings.HasSuffix(o.Key, coverSidecarSuffix) {
				coverKeys[strings.TrimSuffix(o.Key, coverSidecarSuffix)] = o
				continue
			}
			objs = append(objs, o)
		}
		if !parsed.IsTruncated || parsed.NextContinuationToken == "" {
			break
		}
		token = parsed.NextContinuationToken
	}

	modOf := func(o s3Object) int64 {
		if t, err := time.Parse(time.RFC3339, o.LastModified); err == nil {
			return t.Unix()
		}
		return 0
	}
	// Virtual directories carry the newest ModDate beneath them so they only
	// change when their contents do.
	dirMod := make(map[string]int64)
	for _, o := range objs {
		rel := o.Key
		if s3s.Prefix != "" {
			rel = strings.TrimPrefix(rel, s3s.Prefix+"/")
		}
		rel = strings.TrimLeft(rel, "/")
		m := modOf(o)
		for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
			if m > dirMod[d] {
				dirMod[d] = m
			}
		}
	}

	prevSnap := Cache.Load()
	seenDirs := make(map[string]bool)
	for _, o := range objs {
		relKey := o.Key
		if s3s.Prefix != "" {
			relKey = strings.TrimPrefix(relKey, s3s.Prefix+"/")
		}
		relKey = strings.TrimLeft(relKey, "/")
		if relKey == "" {
			continue
		}

		parts := strings.Split(relKey, "/")
		name := parts[len(parts)-1]
		dirParts := parts[:len(parts)-1]

		// Emit virtual directory entries once so ListFileToGrouped builds full trees
		for i := range dirParts {
			dirFull := strings.Join(dirParts[:i+1], "/")
			if seenDirs[dirFull] {
				continue
			}
			seenDirs[dirFull] = true
			parentRel := "/"
			if i > 0 {
				parentRel = "/" + strings.Join(dirParts[:i], "/") + "/"
			}
			ch <- &File{
				Name:    dirParts[i],
				RelPath: parentRel,
				IsDir:   true,
				ModDate: dirMod[dirFull],
			}
		}

		relDir := "/"
		if len(dirParts) > 0 {
			relDir = "/" + strings.Join(dirParts, "/") + "/"
		}
		modUnix := modOf(o)

		f := &File{
			Name:       name,
			Size:       o.Size,
			RelPath:    relDir,
			IsDir:      false,
			ModDate:    modUnix,
			ETag:       strings.Trim(o.ETag, "\""),
			StorageKey: o.Key,
		}
		if metaObj, hasMeta := shadowKeys[o.Key]; hasMeta && metaObj.Size < 65536 {
			cleanMetaETag := strings.Trim(metaObj.ETag, "\"")
			if prev, ok := prevSnap.Get(f.relativePath()); ok && prev.Meta != nil && prev.MetaETag != "" && prev.MetaETag == cleanMetaETag {
				f.Meta = prev.Meta
				f.MetaETag = cleanMetaETag
			} else if meta, err := s3s.fetchShadowMeta(ctx, metaObj.Key); err == nil {
				f.Meta = meta
				f.MetaETag = cleanMetaETag
			}
		}
		if covObj, hasCov := coverKeys[o.Key]; hasCov {
			f.CoverFile = &File{
				Name:        name + coverSidecarSuffix,
				Size:        covObj.Size,
				RelPath:     relDir,
				ContentType: "image/jpeg",
				ModDate:     modOf(covObj),
				ETag:        strings.Trim(covObj.ETag, "\""),
				StorageKey:  covObj.Key,
			}
		}
		ch <- f
	}
}

func (s3s *S3Storage) fetchShadowMeta(ctx context.Context, key string) (*ShadowMeta, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s3s.objectURL(key, nil), nil)
	if err != nil {
		return nil, err
	}
	s3s.signRequest(req, "")
	resp, err := s3s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	var m ShadowMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (s3s *S3Storage) Open(ctx context.Context, f *File) (io.ReadSeekCloser, error) {
	key := f.StorageKey
	if key == "" {
		key = strings.TrimLeft(f.relativePath(), "/")
		if s3s.Prefix != "" {
			key = s3s.Prefix + "/" + key
		}
	}

	// Layer 2: Optional Read-Through Disk Cache
	maxBytes := s3s.CacheMaxMB * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = 256 * 1024 * 1024
	}
	if s3s.CacheDir != "" && s3s.CacheDir != "not-set" && f.Size >= 0 && f.Size <= maxBytes {
		if err := os.MkdirAll(s3s.CacheDir, 0o755); err == nil {
			cacheKey := sha256Hex([]byte(fmt.Sprintf("%s|%s|%d", key, f.ETag, f.ModDate)))
			cachePath := filepath.Join(s3s.CacheDir, cacheKey)
			if cf, err := os.Open(cachePath); err == nil {
				return cf, nil
			}
			// Populate read-through cache atomically
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, s3s.objectURL(key, nil), nil)
			if err == nil {
				s3s.signRequest(req, "")
				if resp, err := s3s.Client.Do(req); err == nil && resp.StatusCode == http.StatusOK {
					tmpPath := cachePath + ".tmp." + fmt.Sprint(time.Now().UnixNano())
					if tf, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600); err == nil {
						if _, copyErr := io.Copy(tf, resp.Body); copyErr == nil {
							tf.Close()
							resp.Body.Close()
							_ = os.Rename(tmpPath, cachePath)
							if cf, err := os.Open(cachePath); err == nil {
								return cf, nil
							}
						} else {
							tf.Close()
							_ = os.Remove(tmpPath)
						}
					}
					resp.Body.Close()
				} else if resp != nil {
					resp.Body.Close()
				}
			}
		}
	}

	// Fallback / Large File: Streaming HTTP Range ReadSeeker
	return &s3RangeReadSeeker{
		ctx:  ctx,
		s3s:  s3s,
		key:  key,
		size: f.Size,
	}, nil
}

type s3RangeReadSeeker struct {
	ctx    context.Context
	s3s    *S3Storage
	key    string
	size   int64
	offset int64
	body   io.ReadCloser
}

func (r *s3RangeReadSeeker) Read(p []byte) (int, error) {
	if r.offset >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.s3s.objectURL(r.key, nil), nil)
		if err != nil {
			return 0, err
		}
		if r.offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", r.offset))
		}
		r.s3s.signRequest(req, "")
		resp, err := r.s3s.Client.Do(req)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			return 0, fmt.Errorf("s3 upstream status %d", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusOK && r.offset > 0 {
			// Upstream ignored Range and sent the object from byte 0.
			if _, err := io.CopyN(io.Discard, resp.Body, r.offset); err != nil {
				resp.Body.Close()
				return 0, err
			}
		}
		r.body = resp.Body
	}
	n, err := r.body.Read(p)
	r.offset += int64(n)
	if errors.Is(err, io.EOF) && r.body != nil {
		r.body.Close()
		r.body = nil
	}
	return n, err
}

func (r *s3RangeReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.offset + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return r.offset, errors.New("invalid whence")
	}
	if next < 0 {
		return r.offset, errors.New("negative seek position")
	}
	if next != r.offset && r.body != nil {
		r.body.Close()
		r.body = nil
	}
	r.offset = next
	return r.offset, nil
}

func (r *s3RangeReadSeeker) Close() error {
	if r.body != nil {
		err := r.body.Close()
		r.body = nil
		return err
	}
	return nil
}

func (s3s *S3Storage) Put(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return s3s.store(ctx, dirs, filename, r, true)
}

// Create uses an If-None-Match conditional write; upstreams that ignore the
// header fall back to Put semantics.
func (s3s *S3Storage) Create(ctx context.Context, dirs []string, filename string, r io.Reader) (string, []string, error) {
	return s3s.store(ctx, dirs, filename, r, false)
}

func (s3s *S3Storage) store(ctx context.Context, dirs []string, filename string, r io.Reader, overwrite bool) (string, []string, error) {
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\\x00") {
		return "", nil, errInvalidPath
	}
	cleanDirs := []string{}
	for _, d := range dirs {
		for _, seg := range strings.FieldsFunc(d, func(c rune) bool { return c == '/' || c == '\\' }) {
			if seg == "." || seg == ".." {
				return "", nil, errInvalidPath
			}
			cleanDirs = append(cleanDirs, seg)
		}
	}
	relParts := append(append([]string{}, cleanDirs...), filename)
	relSlash := "/" + strings.Join(relParts, "/")
	s3Key := strings.TrimLeft(relSlash, "/")
	if s3s.Prefix != "" {
		s3Key = s3s.Prefix + "/" + s3Key
	}

	// Spool uploads larger than 8 MB to a temporary file instead of buffering unboundedly in RAM.
	const maxRAMUpload = 8 << 20
	head, err := io.ReadAll(io.LimitReader(r, maxRAMUpload+1))
	if err != nil {
		return "", nil, err
	}
	var bodySeeker io.ReadSeeker
	var contentLen int64
	var payloadHash string
	if len(head) <= maxRAMUpload {
		bodySeeker = bytes.NewReader(head)
		contentLen = int64(len(head))
		payloadHash = sha256Hex(head)
	} else {
		tf, err := os.CreateTemp("", "silo-s3put-*")
		if err != nil {
			return "", nil, err
		}
		defer func() {
			tf.Close()
			_ = os.Remove(tf.Name())
		}()
		h := sha256.New()
		if _, err := tf.Write(head); err != nil {
			return "", nil, err
		}
		_, _ = h.Write(head)
		n, err := io.Copy(io.MultiWriter(tf, h), r)
		if err != nil {
			return "", nil, err
		}
		if _, err := tf.Seek(0, io.SeekStart); err != nil {
			return "", nil, err
		}
		bodySeeker = tf
		contentLen = int64(len(head)) + n
		payloadHash = hex.EncodeToString(h.Sum(nil))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s3s.objectURL(s3Key, nil), bodySeeker)
	if err != nil {
		return "", nil, err
	}
	req.ContentLength = contentLen
	if !overwrite {
		req.Header.Set("If-None-Match", "*")
	}
	s3s.signRequest(req, payloadHash)
	resp, err := s3s.Client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPreconditionFailed {
		return "", nil, os.ErrExist
	}
	if resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("s3 put failed with status %d", resp.StatusCode)
	}
	return relSlash, cleanDirs, nil
}

func (s3s *S3Storage) Delete(ctx context.Context, f *File) error {
	key := f.StorageKey
	if key == "" {
		key = strings.TrimLeft(f.relativePath(), "/")
		if s3s.Prefix != "" {
			key = s3s.Prefix + "/" + key
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s3s.objectURL(key, nil), nil)
	if err != nil {
		return err
	}
	s3s.signRequest(req, "")
	resp, err := s3s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("s3 delete failed with status %d", resp.StatusCode)
	}
	return nil
}
