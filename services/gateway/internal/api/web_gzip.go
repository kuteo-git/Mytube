package api

import (
	"bytes"
	"compress/gzip"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Text the bundle is made of. Fonts and pictures are compressed already.
var zippable = map[string]bool{".js": true, ".css": true, ".html": true, ".svg": true, ".json": true, ".map": true}

// zippedFiles keeps each file's gzip so it is made once per build, not once
// per request: the assets are fingerprinted and never change under one name.
type zippedFiles struct {
	mu    sync.Mutex
	files map[string]zipped
}

type zipped struct {
	modTime time.Time
	size    int64
	body    []byte
}

func (z *zippedFiles) of(path string, info os.FileInfo) ([]byte, bool) {
	z.mu.Lock()
	kept, ok := z.files[path]
	z.mu.Unlock()
	if ok && kept.modTime.Equal(info.ModTime()) && kept.size == info.Size() {
		return kept.body, true
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if _, err := w.Write(raw); err != nil || w.Close() != nil {
		return nil, false
	}
	z.mu.Lock()
	z.files[path] = zipped{modTime: info.ModTime(), size: info.Size(), body: out.Bytes()}
	z.mu.Unlock()
	return out.Bytes(), true
}

// serveZipped answers with the gzip of a text file when the client takes it,
// and says whether it did.
func (z *zippedFiles) serveZipped(w http.ResponseWriter, r *http.Request, path string, info os.FileInfo) bool {
	ext := filepath.Ext(path)
	if !zippable[ext] {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !takesGzip(r.Header.Get("Accept-Encoding")) {
		return false
	}
	body, ok := z.of(path, info)
	if !ok {
		return false
	}
	if kind := mime.TypeByExtension(ext); kind != "" {
		w.Header().Set("Content-Type", kind)
	}
	w.Header().Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(body))
	return true
}

// takesGzip reads Accept-Encoding: gzip named, and not refused with q=0.
func takesGzip(accept string) bool {
	for _, part := range strings.Split(accept, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q, found := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		if !found {
			return true
		}
		weight, err := strconv.ParseFloat(q, 64)
		return err == nil && weight > 0
	}
	return false
}
