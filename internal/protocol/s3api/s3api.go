package s3api

import (
	"bufio"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/pathutil"
	"github.com/Attumm/silo/internal/storage"
)

type Service struct {
	Cfg           *config.Settings
	Cat           catalog.Reader
	Store         func() storage.Storage
	SetHeader     func(http.ResponseWriter)
	StreamFile    func(http.ResponseWriter, *http.Request, *catalog.File)
	ErrorResponse func(http.ResponseWriter, string, int)
}

func New(
	cfg *config.Settings,
	cat catalog.Reader,
	storeFn func() storage.Storage,
	setHeader func(http.ResponseWriter),
	streamFile func(http.ResponseWriter, *http.Request, *catalog.File),
	errResp func(http.ResponseWriter, string, int),
) *Service {
	return &Service{
		Cfg:           cfg,
		Cat:           cat,
		Store:         storeFn,
		SetHeader:     setHeader,
		StreamFile:    streamFile,
		ErrorResponse: errResp,
	}
}

type s3ListOut struct {
	XMLName               xml.Name         `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name                  string           `xml:"Name"`
	Prefix                string           `xml:"Prefix"`
	Delimiter             string           `xml:"Delimiter,omitempty"`
	KeyCount              int              `xml:"KeyCount"`
	MaxKeys               int              `xml:"MaxKeys"`
	IsTruncated           bool             `xml:"IsTruncated"`
	NextContinuationToken string           `xml:"NextContinuationToken,omitempty"`
	Contents              []s3OutObject    `xml:"Contents"`
	CommonPrefixes        []s3CommonPrefix `xml:"CommonPrefixes,omitempty"`
}

type s3OutObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
	StorageClass string `xml:"StorageClass"`
}

type s3CommonPrefix struct {
	Prefix string `xml:"Prefix"`
}

func decodeSubPath(r *http.Request, mountPrefix string) (string, error) {
	escaped := r.URL.EscapedPath()
	if escaped == "" {
		escaped = r.URL.Path
	}
	trimmed := strings.TrimPrefix(escaped, mountPrefix)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "/", nil
	}
	segs := strings.Split(trimmed, "/")
	for i, s := range segs {
		u, err := url.PathUnescape(s)
		if err != nil {
			return "", err
		}
		segs[i] = u
	}
	return "/" + strings.Join(segs, "/"), nil
}

func drainSmallUnreadBody(r *http.Request) {
	if r != nil && r.Body != nil && r.ContentLength >= 0 && r.ContentLength <= 64<<10 {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	}
}

func (s *Service) verifyWriteAccess(w http.ResponseWriter, r *http.Request) bool {
	if s.Cfg.Get("readonly") == "true" {
		drainSmallUnreadBody(r)
		s.ErrorResponse(w, "Server is in read-only mode", http.StatusForbidden)
		return false
	}
	apiKey := s.Cfg.Get("apikey")
	if apiKey == "" || apiKey == "not-set" {
		return true
	}
	if pathutil.SecretEqual(r.Header.Get("X-API-Key"), apiKey) {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && pathutil.SecretEqual(strings.TrimPrefix(auth, "Bearer "), apiKey) {
		return true
	}
	if payloadHash, ok := CheckIncomingSigV4(r, apiKey); ok {
		if isHexSHA256(payloadHash) && r.Body != nil {
			r.Body = &sha256VerifyingReader{rc: r.Body, h: sha256.New(), want: payloadHash}
		}
		return true
	}
	drainSmallUnreadBody(r)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>SignatureDoesNotMatch</Code><Message>Access Denied</Message></Error>`))
	return false
}

const sigV4MaxSkew = 15 * time.Minute

func VerifyIncomingSigV4(r *http.Request, secretKey string) bool {
	_, ok := CheckIncomingSigV4(r, secretKey)
	return ok
}

func CheckIncomingSigV4(r *http.Request, secretKey string) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
		return "", false
	}
	rest := strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 ")
	fields := make(map[string]string)
	for _, part := range strings.Split(rest, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			fields[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	cred := fields["Credential"]
	signedHdrsStr := fields["SignedHeaders"]
	gotSig := fields["Signature"]
	if cred == "" || signedHdrsStr == "" || gotSig == "" {
		return "", false
	}
	credParts := strings.Split(cred, "/")
	if len(credParts) != 5 || credParts[4] != "aws4_request" {
		return "", false
	}
	dateStamp, region, service := credParts[1], credParts[2], credParts[3]
	amzDate := r.Header.Get("x-amz-date")
	if amzDate == "" {
		amzDate = r.Header.Get("Date")
	}
	signedAt, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil || time.Since(signedAt).Abs() > sigV4MaxSkew || signedAt.Format("20060102") != dateStamp {
		return "", false
	}
	payloadHash := r.Header.Get("x-amz-content-sha256")
	if payloadHash == "" {
		payloadHash = "UNSIGNED-PAYLOAD"
	}

	canonicalURI := storage.AWSEncodePath(r.URL.Path)
	q := r.URL.Query()
	qKeys := make([]string, 0, len(q))
	for k := range q {
		qKeys = append(qKeys, k)
	}
	sort.Strings(qKeys)
	var qParts []string
	for _, k := range qKeys {
		vals := q[k]
		sort.Strings(vals)
		for _, v := range vals {
			qParts = append(qParts, storage.AWSEscape(k)+"="+storage.AWSEscape(v))
		}
	}
	canonicalQuery := strings.Join(qParts, "&")

	hdrNames := strings.Split(signedHdrsStr, ";")
	var canonHdrs strings.Builder
	for _, hn := range hdrNames {
		hn = strings.ToLower(strings.TrimSpace(hn))
		var val string
		if hn == "host" {
			val = r.Host
		} else {
			val = strings.Join(r.Header.Values(hn), ",")
		}
		val = strings.Join(strings.Fields(strings.TrimSpace(val)), " ")
		canonHdrs.WriteString(hn + ":" + val + "\n")
	}

	canonicalReq := strings.Join([]string{
		r.Method,
		canonicalURI,
		canonicalQuery,
		canonHdrs.String(),
		signedHdrsStr,
		payloadHash,
	}, "\n")

	credScope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credScope,
		storage.SHA256Hex([]byte(canonicalReq)),
	}, "\n")

	kDate := storage.HMACSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := storage.HMACSHA256(kDate, region)
	kService := storage.HMACSHA256(kRegion, service)
	kSigning := storage.HMACSHA256(kService, "aws4_request")
	wantSig := hex.EncodeToString(storage.HMACSHA256(kSigning, stringToSign))
	return payloadHash, subtle.ConstantTimeCompare([]byte(strings.ToLower(gotSig)), []byte(wantSig)) == 1
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type sha256VerifyingReader struct {
	rc   io.ReadCloser
	h    hash.Hash
	want string
}

func (v *sha256VerifyingReader) Read(p []byte) (int, error) {
	n, err := v.rc.Read(p)
	v.h.Write(p[:n])
	if err == io.EOF && hex.EncodeToString(v.h.Sum(nil)) != strings.ToLower(v.want) {
		return n, errors.New("x-amz-content-sha256 mismatch")
	}
	return n, err
}

func (v *sha256VerifyingReader) Close() error { return v.rc.Close() }

func (s *Service) Handler(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("s3-api") != "true" {
		http.NotFound(w, r)
		return
	}
	if s.SetHeader != nil {
		s.SetHeader(w)
	}
	decodedRel, decErr := decodeSubPath(r, "/s3")
	if decErr != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	trimmed := strings.TrimLeft(decodedRel, "/")

	snap := s.Cat.Load()
	key := trimmed
	bucketName := "silo"
	if key != "" {
		if slash := strings.IndexByte(key, '/'); slash < 0 {
			f, exists := snap.Get("/" + key)
			if !exists || f.IsDir {
				bucketName = key
				key = ""
			}
		} else {
			firstSeg := key[:slash]
			rest := key[slash+1:]
			f, exists := snap.Get("/" + key)
			if !exists || f.IsDir {
				bucketName = firstSeg
				key = rest
			}
		}
	}

	if key == "" && r.Method == http.MethodGet {
		handleS3ListObjects(w, r, snap, bucketName)
		return
	}
	if key == "" && r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	cacheKey := "/" + strings.TrimLeft(key, "/")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		f, ok := snap.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.ETag != "" {
			w.Header().Set("ETag", `"`+f.ETag+`"`)
		}
		s.StreamFile(w, r, f)
	case http.MethodPut:
		if !s.verifyWriteAccess(w, r) {
			return
		}
		defer r.Body.Close()
		parts := pathutil.RemoveEmpty(strings.Split(key, "/"))
		if len(parts) == 0 {
			s.ErrorResponse(w, "Invalid S3 key", http.StatusBadRequest)
			return
		}
		fname := parts[len(parts)-1]
		dirs := parts[:len(parts)-1]
		var bodyReader io.Reader = r.Body
		if strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") ||
			strings.HasPrefix(r.Header.Get("x-amz-content-sha256"), "STREAMING-") {
			bodyReader = NewAWSChunkedReader(r.Body)
		}
		hasher := md5.New()
		tee := io.TeeReader(bodyReader, hasher)
		if _, _, err := s.Store().Put(r.Context(), dirs, fname, tee); err != nil {
			s.ErrorResponse(w, "Unable to store object", http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"`+hex.EncodeToString(hasher.Sum(nil))+`"`)
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		if !s.verifyWriteAccess(w, r) {
			return
		}
		f, ok := snap.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := s.Store().Delete(r.Context(), f); err != nil {
			s.ErrorResponse(w, "Unable to delete object", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		drainSmallUnreadBody(r)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func handleS3ListObjects(w http.ResponseWriter, r *http.Request, snap *catalog.Snapshot, bucket string) {
	q := r.URL.Query()
	prefix := q.Get("prefix")
	delimiter := q.Get("delimiter")
	maxKeys := 1000
	if mk, err := strconv.Atoi(q.Get("max-keys")); err == nil && mk > 0 && mk < maxKeys {
		maxKeys = mk
	}

	type listEntry struct {
		key string
		obj *s3OutObject
	}
	var entries []listEntry
	seenPrefix := make(map[string]bool)
	for _, f := range snap.Items {
		if f.IsDir {
			continue
		}
		s3Key := strings.TrimLeft(f.RelativePath(), "/")
		if prefix != "" && !strings.HasPrefix(s3Key, prefix) {
			continue
		}
		if delimiter != "" {
			rest := strings.TrimPrefix(s3Key, prefix)
			if idx := strings.Index(rest, delimiter); idx >= 0 {
				cp := prefix + rest[:idx+len(delimiter)]
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					entries = append(entries, listEntry{key: cp})
				}
				continue
			}
		}
		etag := f.ETag
		if etag == "" {
			etag = fmt.Sprintf("%x-%x", f.ModDate, f.Size)
		}
		entries = append(entries, listEntry{key: s3Key, obj: &s3OutObject{
			Key:          s3Key,
			LastModified: time.Unix(f.ModDate, 0).UTC().Format(time.RFC3339),
			ETag:         `"` + etag + `"`,
			Size:         f.Size,
			StorageClass: "STANDARD",
		}})
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	if tok := q.Get("continuation-token"); tok != "" {
		idx := sort.Search(len(entries), func(i int) bool { return entries[i].key > tok })
		entries = entries[idx:]
	}
	truncated := false
	nextToken := ""
	if len(entries) > maxKeys {
		entries = entries[:maxKeys]
		nextToken = entries[maxKeys-1].key
		truncated = true
	}

	contents := []s3OutObject{}
	var prefixes []s3CommonPrefix
	for _, e := range entries {
		if e.obj != nil {
			contents = append(contents, *e.obj)
		} else {
			prefixes = append(prefixes, s3CommonPrefix{Prefix: e.key})
		}
	}

	resp := s3ListOut{
		Name:                  bucket,
		Prefix:                prefix,
		Delimiter:             delimiter,
		KeyCount:              len(entries),
		MaxKeys:               maxKeys,
		IsTruncated:           truncated,
		NextContinuationToken: nextToken,
		Contents:              contents,
		CommonPrefixes:        prefixes,
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(resp)
}

type awsChunkedReader struct {
	br        *bufio.Reader
	remaining int64
	needCRLF  bool
	eof       bool
}

func NewAWSChunkedReader(r io.Reader) io.Reader {
	return &awsChunkedReader{br: bufio.NewReader(r)}
}

func (a *awsChunkedReader) Read(p []byte) (int, error) {
	if a.eof {
		return 0, io.EOF
	}
	for a.remaining == 0 {
		if a.needCRLF {
			if _, err := a.br.ReadString('\n'); err != nil {
				return 0, err
			}
			a.needCRLF = false
		}
		line, err := a.br.ReadString('\n')
		if err != nil {
			return 0, err
		}
		header := strings.TrimSpace(line)
		if semi := strings.IndexByte(header, ';'); semi >= 0 {
			header = strings.TrimSpace(header[:semi])
		}
		if header == "" || len(header) > 16 {
			return 0, errors.New("invalid aws-chunked header")
		}
		sz, err := strconv.ParseInt(header, 16, 64)
		if err != nil || sz < 0 {
			return 0, errors.New("invalid aws-chunked size")
		}
		if sz == 0 {
			a.eof = true
			return 0, io.EOF
		}
		a.remaining = sz
		a.needCRLF = true
	}

	toRead := int64(len(p))
	if toRead > a.remaining {
		toRead = a.remaining
	}
	n, err := a.br.Read(p[:toRead])
	a.remaining -= int64(n)
	if errors.Is(err, io.EOF) && a.remaining > 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}
