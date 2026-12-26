package ui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/url"
	"sync"
)

// gzipWriters keeps compressors between answers, since a new one allocates
// close to a megabyte. A page repeats itself so much that the fastest level
// is enough.
var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return zw
}}

// sendPage answers r with body, a whole page, compressed when it may be.
func sendPage(w http.ResponseWriter, r *http.Request, status int, body []byte) {
	if status != http.StatusOK || !mayCompress(r.URL) {
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	w.Header().Set("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		_, _ = w.Write(body)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	zw := gzipWriters.Get().(*gzip.Writer)
	defer gzipWriters.Put(zw)
	zw.Reset(w)
	_, _ = zw.Write(body)
	_ = zw.Close()
	// The pool must not keep the answer w holds.
	zw.Reset(io.Discard)
}

// mayCompress reports whether the page at u may be compressed. The size of
// a compressed page tells whoever watches the network whether text of the
// request, repeated in the page, matches text the page holds (BREACH). So
// Writ compresses only pages that show no change, log, or audit row, and
// only when the page repeats nothing the request chose: without a query, or
// with an environment alone, since these pages refuse one the reader may
// not read. Plans, runs, and the audit log must never be added here.
func mayCompress(u *url.URL) bool {
	switch u.Path {
	case "/ui/", "/ui/stacks":
		return u.RawQuery == "" || u.RawQuery == url.Values{"env": {u.Query().Get("env")}}.Encode()
	case "/ui/settings":
		return u.RawQuery == ""
	}
	return false
}
