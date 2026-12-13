package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed static/*
var assets embed.FS

func Handler() http.Handler {
	root, _ := fs.Sub(assets, "static")
	h := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app.js", "/style.css", "/maintenance-data.js":
			w.Header().Set("Cache-Control", "no-cache")
			h.ServeHTTP(w, r)
			return
		}
		path := strings.TrimSuffix(r.URL.Path, "/")
		switch path {
		case "", "/agents", "/groups", "/jobs", "/templates", "/alerts", "/users", "/audit", "/applications", "/files", "/maintenance":
		default:
			http.NotFound(w, r)
			return
		}
		if path != "" && path != r.URL.Path {
			location := *r.URL
			location.Path, location.RawPath = path, ""
			http.Redirect(w, r, location.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		shell := r.Clone(r.Context())
		shell.URL.Path, shell.URL.RawPath = "/", ""
		h.ServeHTTP(w, shell)
	})
}
