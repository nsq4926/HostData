// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:ui/dist
var embeddedUI embed.FS

type UI struct {
	staticDir string
	fsys      fs.FS
}

func NewUI(staticDir string) (*UI, error) {
	if staticDir != "" {
		return &UI{staticDir: staticDir}, nil
	}
	sub, err := fs.Sub(embeddedUI, "ui/dist")
	if err != nil {
		return nil, err
	}
	return &UI{fsys: sub}, nil
}

func (u *UI) read(name string) ([]byte, error) {
	if u.staticDir != "" {
		return os.ReadFile(filepath.Join(u.staticDir, filepath.FromSlash(strings.TrimPrefix(name, "/"))))
	}
	return fs.ReadFile(u.fsys, strings.TrimPrefix(name, "/"))
}

func (u *UI) exists(name string) bool {
	if u.staticDir != "" {
		st, err := os.Stat(filepath.Join(u.staticDir, filepath.FromSlash(strings.TrimPrefix(name, "/"))))
		return err == nil && !st.IsDir()
	}
	st, err := fs.Stat(u.fsys, strings.TrimPrefix(name, "/"))
	return err == nil && !st.IsDir()
}

func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "未知接口")
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/" {
		p = "/index.html"
	}
	if !u.exists(p) {
		if path.Ext(p) != "" && p != "/index.html" {
			http.NotFound(w, r)
			return
		}
		p = "/index.html"
	}
	data, err := u.read(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(path.Ext(p))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasPrefix(p, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	if p == "/index.html" {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'self'")
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
