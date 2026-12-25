package ui

import (
	"compress/gzip"
	"crypto/rand"
	"io"
	"net/http"
	"strings"
	"sync"
)

// gzipMin is the smallest answer worth compressing: a smaller one takes
// one packet either way.
const gzipMin = 1024

// gzipWriters keeps compressors between answers, since a new one allocates
// close to a megabyte. A page repeats itself so much that the fastest level
// is enough.
var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return zw
}}

// send answers r with body, a whole page or document whose Content-Type is
// set, compressed when it may be.
func send(w http.ResponseWriter, r *http.Request, status int, body []byte) {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding, Sec-Fetch-Site")
	if len(body) < gzipMin || !mayCompress(r, status) {
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	h.Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	zw := gzipWriters.Get().(*gzip.Writer)
	defer gzipWriters.Put(zw)
	zw.Reset(w)
	// A page that reloads itself repeats another site's query as Writ's
	// own request every few seconds at most. Up to 255 bytes at random
	// make a watcher need many of those for each guess.
	var n [1]byte
	_, _ = rand.Read(n[:])
	zw.Comment = strings.Repeat("-", int(n[0]))
	_, _ = zw.Write(body)
	_ = zw.Close()
	// The pool must not keep the answer w holds.
	zw.Reset(io.Discard)
}

// mayCompress reports whether the answer to r may be compressed. The size
// of a compressed page tells whoever watches the network whether text of
// the request, repeated in the page, matches text the page holds (BREACH).
// So another site must not choose that text: Writ compresses an answer to
// a request that its own pages began, or that no site did, and to a link
// from elsewhere only when the link has no query and names a page that
// exists. A page must therefore refuse a path that names nothing, however
// the path is escaped.
func mayCompress(r *http.Request, status int) bool {
	if !acceptsGzip(r) {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	}
	return status == http.StatusOK && r.URL.RawQuery == ""
}
