package miniapp

import (
	"html/template"
	"io/fs"
	"net/http"
)

// App declares a Telegram Mini App mounted by Server under /app/{ID}/.
// Templates should be backed by a package-level //go:embed filesystem; Server
// parses and clones all templates once during NewServer.
type App struct {
	ID        string
	Title     string
	Templates fs.FS
	Static    fs.FS
	FuncMap   template.FuncMap
	Setup     func(r *Router)
}

// AppInfo describes a registered Mini App and its mounted URL prefix.
type AppInfo struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	BasePath string `json:"base_path"`
}

// Router registers HTTP handlers for a single App scoped beneath /app/{ID}/.
type Router struct {
	appID    string
	basePath string
	mux      *http.ServeMux
	renderer Renderer
}

// Handle registers handler for pattern on the app's ServeMux.
func (r *Router) Handle(pattern string, handler http.Handler) {
	r.mux.Handle(pattern, handler)
}

// Renderer returns the pre-parsed Renderer for the app.
func (r *Router) Renderer() Renderer {
	return r.renderer
}

// AppID returns the app's identifier.
func (r *Router) AppID() string {
	return r.appID
}

// BasePath returns the URL prefix at which the app is mounted (e.g. "/app/viewer/").
func (r *Router) BasePath() string {
	return r.basePath
}
