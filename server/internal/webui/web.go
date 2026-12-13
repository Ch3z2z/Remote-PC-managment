package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/*
var assets embed.FS

func Handler() http.Handler {
	root, _ := fs.Sub(assets, "static")
	h := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/app.js", "/style.css":
			w.Header().Set("Cache-Control", "no-cache")
			h.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}
