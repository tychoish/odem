package miniapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func TestCustomLayoutConcurrentPages(t *testing.T) {
	app := fstest.MapFS{
		"first.html":    &fstest.MapFile{Data: []byte(`{{define "content"}}{{template "badge" .}}{{end}}{{define "badge"}}first {{.}}{{end}}`)},
		"second.html":   &fstest.MapFile{Data: []byte(`{{define "content"}}{{template "badge" .}}{{end}}{{define "badge"}}second {{.}}{{end}}`)},
		"partials.html": &fstest.MapFile{Data: []byte(`{{define "badge"}}shared {{.}}{{end}}`)},
	}
	layout := fstest.MapFS{"templates/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}<main>{{template "content" .Data}}</main>{{end}}`)}}
	r, err := NewTemplateRenderer(app, RenderOptions{LayoutFS: layout})
	if err != nil {
		t.Fatal(err)
	}
	partial := httptest.NewRecorder()
	if err := r.RenderPartial(partial, "badge", "test"); err != nil {
		t.Fatal(err)
	}
	if got := partial.Body.String(); got != "shared test" {
		t.Fatalf("shared partial = %q", got)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, tc := range []struct{ name, want string }{{"first.html", "<main>first test</main>"}, {"second.html", "<main>second test</main>"}} {
				rec := httptest.NewRecorder()
				if err := r.RenderPage(rec, httptest.NewRequest(http.MethodGet, "/", nil), tc.name, "test"); err != nil {
					t.Error(err)
					continue
				}
				if got := rec.Body.String(); got != tc.want {
					t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
				}
			}
		}()
	}
	wg.Wait()
}

func TestPageOverridePreservesLayoutEscaping(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{
		"page.html": &fstest.MapFile{Data: []byte(`{{define "content"}}{{.}}{{end}}`)},
	}
	layout := fstest.MapFS{
		"templates/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}<a title="{{template "content" .Data}}">link</a>{{end}}`)},
	}
	r, err := NewTemplateRenderer(app, RenderOptions{LayoutFS: layout})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := r.RenderPage(rec, httptest.NewRequest(http.MethodGet, "/", nil), "page.html", `"><script>alert(1)</script>`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), `<script>`) || !strings.Contains(rec.Body.String(), `&lt;script&gt;`) {
		t.Fatalf("layout failed to escape page data: %s", rec.Body.String())
	}
}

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
		if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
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

func BenchmarkRenderer(b *testing.B) {
	for _, n := range []int{10, 100, 500} {
		for _, mode := range []string{"default", "custom", "conflicting"} {
			b.Run(fmt.Sprintf("pages=%d/%s", n, mode), func(b *testing.B) {
				pages := fstest.MapFS{}
				for i := 0; i < n; i++ {
					definition := fmt.Sprintf(`{{define "content"}}hello{{end}}{{define "partial-%d"}}partial{{end}}`, i)
					if mode == "conflicting" {
						definition = fmt.Sprintf(`{{define "content"}}{{template "badge" .}}{{end}}{{define "badge"}}page %d{{end}}`, i)
					}
					pages[fmt.Sprintf("page-%d.html", i)] = &fstest.MapFile{Data: []byte(definition)}
				}
				var opts RenderOptions
				if mode != "default" {
					opts.LayoutFS = fstest.MapFS{"templates/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}{{template "content" .Data}}{{end}}{{define "badge"}}shared{{end}}`)}}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					if _, err := NewTemplateRenderer(pages, opts); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestCustomLayoutContentPipeline(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{"page.html": &fstest.MapFile{Data: []byte(`{{define "content"}}Hello {{.}}{{end}}`)}}
	layout := fstest.MapFS{"templates/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}{{template "content" .Data.Name}}{{end}}`)}}
	renderer, err := NewTemplateRenderer(app, RenderOptions{LayoutFS: layout})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := renderer.RenderPage(rec, httptest.NewRequest(http.MethodGet, "/", nil), "page.html", struct{ Name string }{"Alice"}); err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != "Hello Alice" {
		t.Fatalf("got %q", got)
	}
}

func TestPageLocalDefinitionsAndPartialPage(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{
		"a.html":       &fstest.MapFile{Data: []byte(`{{define "content"}}{{template "badge" .}}{{end}}{{define "badge"}}first{{end}}`)},
		"b.html":       &fstest.MapFile{Data: []byte(`{{define "content"}}{{template "badge" .}}{{end}}{{define "badge"}}second{{end}}`)},
		"partial.html": &fstest.MapFile{Data: []byte(`{{define "other"}}partial{{end}}`)},
	}
	renderer, err := NewTemplateRenderer(app, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.html": "first", "b.html": "second"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("HX-Request", "true")
		if err := renderer.RenderPage(rec, req, name, nil); err != nil {
			t.Fatal(err)
		}
		if got := rec.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestPartialFileIsNotPage(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{
		"a.html":       &fstest.MapFile{Data: []byte(`{{define "content"}}first{{end}}`)},
		"b.html":       &fstest.MapFile{Data: []byte(`{{define "content"}}second{{end}}`)},
		"partial.html": &fstest.MapFile{Data: []byte(`{{define "other"}}partial{{end}}`)},
	}
	renderer, err := NewTemplateRenderer(app, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("HX-Request", "true")
	if err := renderer.RenderPage(rec, req, "partial.html", nil); err == nil {
		t.Fatal("partial file must not be treated as a page")
	}
}
