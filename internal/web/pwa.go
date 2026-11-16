package web

import (
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// poster serve um pôster do diretório do vault. Fica atrás do auth: sem
// sessão não há listagem nem arquivo. A leitura usa os.Root, então nome com
// "../" não sai do diretório de pôsteres.
func (s *Server) poster(w http.ResponseWriter, r *http.Request) {
	if s.posterDir == "" {
		http.NotFound(w, r)
		return
	}
	dir, err := os.OpenRoot(s.posterDir)
	if err != nil {
		slog.Error("abrir diretório de pôsteres", "error", err)
		http.NotFound(w, r)
		return
	}
	defer dir.Close()

	f, err := dir.Open(filepath.FromSlash(r.PathValue("name")))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		// Diretório nunca lista: só arquivo existente sai daqui.
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request, name, contentType, cacheControl string) {
	data, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.writeAsset(w, r, contentType, cacheControl, data)
}

// staticAsset serve /static/* do embed (css, js, ícones) com ETag e gzip.
func (s *Server) staticAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	s.serveStatic(w, r, name, contentType, "public, max-age=3600")
}

// acceptsGzip checa o Accept-Encoding do cliente. q=0 ("gzip;q=0") é raro o
// bastante para não justificar um parser completo.
func acceptsGzip(r *http.Request) bool {
	return r != nil && strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip")
}

// compressible diz se vale comprimir o tipo. Imagem/fonte já vem comprimida.
func compressible(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.HasPrefix(ct, "text/") ||
		strings.HasPrefix(ct, "application/json") ||
		strings.HasPrefix(ct, "application/manifest+json") ||
		strings.HasPrefix(ct, "image/svg+xml")
}

// writeAsset escreve um asset com ETag e cache: a segunda visita vira 304 (ou
// nem sai do disco do browser, dentro do max-age).
func (s *Server) writeAsset(w http.ResponseWriter, r *http.Request, contentType, cacheControl string, data []byte) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", cacheControl)
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !compressible(contentType) {
		_, _ = w.Write(data)
		return
	}
	h.Set("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		_, _ = w.Write(data)
		return
	}
	h.Set("Content-Encoding", "gzip")
	gz := gzip.NewWriter(w)
	_, _ = gz.Write(data)
	_ = gz.Close()
}
