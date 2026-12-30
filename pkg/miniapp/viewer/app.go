package viewer

import (
	"embed"
	"net/http"

	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/miniapp"
)

//go:embed templates/*.html
var viewerTemplates embed.FS

// NewApp constructs the Minutes Data Viewer Mini App wrapping pkg/dispatch
// operations and leader/song/singing autocomplete against conn.
func NewApp(conn *db.Connection) miniapp.App {
	c := newCache(conn)
	replacer := newMarkdownReplacer()
	return miniapp.App{
		ID:        "viewer",
		Title:     "Minutes Viewer",
		Templates: viewerTemplates,
		Setup: func(r *miniapp.Router) {
			h := &handlers{
				markdownReplacer: replacer,
				conn:             conn,
				cache:            c,
				renderer:         r.Renderer(),
			}
			r.Handle("GET /", http.HandlerFunc(h.handleHome))
			r.Handle("GET /op/{name}", http.HandlerFunc(h.handleOp))
			r.Handle("GET /op/{name}/run", http.HandlerFunc(h.handleRunOp))
			r.Handle("GET /search/leaders", http.HandlerFunc(h.handleSearchLeaders))
			r.Handle("GET /search/songs", http.HandlerFunc(h.handleSearchSongs))
			r.Handle("GET /search/singings", http.HandlerFunc(h.handleSearchSingings))
		},
	}
}
