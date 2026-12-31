package miniapp

import (
	"embed"
	"io/fs"
	"net/http"
)

// StaticPrefix is the URL path prefix under which shared framework static
// assets are served unauthenticated.
const StaticPrefix = "/static/miniapp/"

// DefaultHTMXCDNURL is the default CDN URL for HTMX when local asset mode is disabled.
const DefaultHTMXCDNURL = "https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js"

// LocalHTMXPath is the embedded asset path for the vendored HTMX script.
const LocalHTMXPath = "/static/miniapp/htmx.min.js"

//go:embed static/*
var staticFS embed.FS

//go:embed templates/*.html
var layoutFS embed.FS

// StaticHandler returns an http.Handler serving shared Miniapp static assets
// (htmx.min.js, miniapp.css, miniapp.js) from the embedded filesystem.
func StaticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix(StaticPrefix, http.FileServerFS(sub))
}
