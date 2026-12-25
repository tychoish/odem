package miniapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTemplateRendererFullVsHTMX(t *testing.T) {
	t.Parallel()

	appFS := fstest.MapFS{
		"templates/home.html": &fstest.MapFile{
			Data: []byte(`{{define "content"}}<div id="home">Hello {{.Name}} {{template "badge" .Badge}}</div>{{end}}`),
		},
		"templates/other.html": &fstest.MapFile{
			Data: []byte(`{{define "content"}}<div id="other">Other {{.Name}}</div>{{end}}`),
		},
		"templates/partials.html": &fstest.MapFile{
			Data: []byte(`{{define "badge"}}<span class="badge">{{.}}</span>{{end}}`),
		},
	}

	t.Run("production prefers configured CDN URL", func(t *testing.T) {
		t.Parallel()
		r, err := NewTemplateRenderer(appFS, RenderOptions{
			Title:      "Test App",
			BasePath:   "/app/test/",
			HTMXCDNURL: "https://cdn.example.com/htmx.min.js",
		})
		if err != nil {
			t.Fatalf("NewTemplateRenderer: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/app/test/", nil)
		rec := httptest.NewRecorder()
		if err := r.RenderPage(rec, req, "home.html", struct{ Name, Badge string }{"World", "ok"}); err != nil {
			t.Fatalf("RenderPage: %v", err)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<!DOCTYPE html>") {
			t.Errorf("expected full layout HTML, got:\n%s", body)
		}
		if !strings.Contains(body, `src="https://cdn.example.com/htmx.min.js"`) {
			t.Errorf("expected CDN HTMX URL, got:\n%s", body)
		}
		if !strings.Contains(body, "Hello World") || !strings.Contains(body, `<span class="badge">ok</span>`) {
			t.Errorf("expected content + partial, got:\n%s", body)
		}

		// Verify second page template did not clobber first page's "content" block.
		rec2 := httptest.NewRecorder()
		if err := r.RenderPage(rec2, req, "other.html", struct{ Name string }{"Second"}); err != nil {
			t.Fatalf("RenderPage other: %v", err)
		}
		if !strings.Contains(rec2.Body.String(), `<div id="other">Other Second</div>`) {
			t.Errorf("expected other page content, got:\n%s", rec2.Body.String())
		}
	})

	t.Run("local assets mode uses embedded htmx.min.js", func(t *testing.T) {
		t.Parallel()
		r, err := NewTemplateRenderer(appFS, RenderOptions{
			Title:       "Test App",
			BasePath:    "/app/test/",
			HTMXCDNURL:  "https://cdn.example.com/htmx.min.js",
			LocalAssets: true,
		})
		if err != nil {
			t.Fatalf("NewTemplateRenderer: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/app/test/", nil)
		rec := httptest.NewRecorder()
		if err := r.RenderPage(rec, req, "home.html", struct{ Name, Badge string }{"Local", "v2"}); err != nil {
			t.Fatalf("RenderPage: %v", err)
		}
		if !strings.Contains(rec.Body.String(), `src="/static/miniapp/htmx.min.js"`) {
			t.Errorf("expected local HTMX URL, got:\n%s", rec.Body.String())
		}
	})

	t.Run("dev mode also uses embedded htmx.min.js", func(t *testing.T) {
		t.Parallel()
		r, err := NewTemplateRenderer(appFS, RenderOptions{
			Title:      "Test App",
			BasePath:   "/app/test/",
			HTMXCDNURL: "https://cdn.example.com/htmx.min.js",
			DevMode:    true,
		})
		if err != nil {
			t.Fatalf("NewTemplateRenderer: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/app/test/", nil)
		rec := httptest.NewRecorder()
		if err := r.RenderPage(rec, req, "home.html", struct{ Name, Badge string }{"Dev", "v2"}); err != nil {
			t.Fatalf("RenderPage: %v", err)
		}
		if !strings.Contains(rec.Body.String(), `src="/static/miniapp/htmx.min.js"`) {
			t.Errorf("expected local HTMX URL in DevMode, got:\n%s", rec.Body.String())
		}
	})

	t.Run("HTMX request returns bare content fragment", func(t *testing.T) {
		t.Parallel()
		r, err := NewTemplateRenderer(appFS, RenderOptions{Title: "Test App"})
		if err != nil {
			t.Fatalf("NewTemplateRenderer: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/app/test/", nil)
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		if err := r.RenderPage(rec, req, "home.html", struct{ Name, Badge string }{"Frag", "x"}); err != nil {
			t.Fatalf("RenderPage: %v", err)
		}
		body := rec.Body.String()
		if strings.Contains(body, "<!DOCTYPE html>") || strings.Contains(body, "<html") {
			t.Errorf("HTMX response should not include layout shell:\n%s", body)
		}
		if !strings.Contains(body, `<div id="home">Hello Frag`) {
			t.Errorf("unexpected fragment:\n%s", body)
		}
	})

	t.Run("RenderPartial renders named block only", func(t *testing.T) {
		t.Parallel()
		r, err := NewTemplateRenderer(appFS, RenderOptions{Title: "Test App"})
		if err != nil {
			t.Fatalf("NewTemplateRenderer: %v", err)
		}
		rec := httptest.NewRecorder()
		if err := r.RenderPartial(rec, "badge", "NEW"); err != nil {
			t.Fatalf("RenderPartial: %v", err)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != `<span class="badge">NEW</span>` {
			t.Errorf("got %q", got)
		}
	})
}
