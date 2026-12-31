package viewer

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tychoish/fun/srv"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/miniapp"
	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) *db.Connection {
	t.Helper()
	ctx, cancel := context.WithCancel(srv.WithCleanup(context.Background()))
	t.Cleanup(cancel)

	conf := &odem.Configuration{}
	conf.Settings.ManualReloadDB = true
	ctx = odem.WithConfiguration(ctx, conf)

	conn, err := db.Connect(ctx)
	if err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	return conn
}

func newTestServer(t *testing.T, conn *db.Connection, localAssets bool) *miniapp.Server {
	t.Helper()
	conf := &odem.Configuration{}
	conf.Miniapp.DevMode = localAssets
	conf.Miniapp.LocalAssets = localAssets
	conf.Miniapp.HTMXCDNURL = "https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js"
	if !localAssets {
		// Still allow test requests without Telegram token via direct dev user bypass only in localAssets tests.
		conf.Telegram.BotToken = "test-token"
	}
	s, err := miniapp.NewServer(miniapp.Config{BotToken: conf.Telegram.BotToken, DevMode: conf.Miniapp.DevMode, LocalAssets: conf.Miniapp.LocalAssets, HTMXCDNURL: conf.Miniapp.HTMXCDNURL}, NewApp(conn))
	if err != nil {
		t.Fatalf("miniapp.NewServer: %v", err)
	}
	return s
}

func TestViewerHomeAndFilter(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, nil, true)

	t.Run("full home page lists operations with local htmx", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /app/viewer/ status=%d body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<!DOCTYPE html>") {
			t.Errorf("expected full layout HTML")
		}
		if !strings.Contains(body, `src="/static/miniapp/htmx.min.js"`) {
			t.Errorf("expected local htmx script URL, got:\n%s", body)
		}
		for _, op := range []string{"most-led", "buddies", "songs", "lyrics"} {
			if !strings.Contains(body, op) {
				t.Errorf("home page missing op %q", op)
			}
		}
	})

	t.Run("HTMX filter returns bare op_list partial", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/?q=lyrics", nil)
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET filter status=%d", rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "<!DOCTYPE html>") {
			t.Errorf("HTMX partial must not wrap layout")
		}
		if !strings.Contains(body, `id="op-list"`) || !strings.Contains(body, "lyrics") {
			t.Errorf("unexpected filtered op list:\n%s", body)
		}
		if strings.Contains(body, "/app/viewer/op/buddies") {
			t.Errorf("filtered op list should exclude buddies:\n%s", body)
		}
	})

	t.Run("op page renders parameter form", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/op/most-led", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET op/most-led status=%d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `hx-get="/app/viewer/search/leaders`) {
			t.Errorf("expected leader autocomplete wiring:\n%s", body)
		}
		if !strings.Contains(body, `action="/app/viewer/op/most-led/run"`) {
			t.Errorf("expected op run form action:\n%s", body)
		}
	})

	t.Run("unknown op returns 404", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/op/does-not-exist", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET unknown op status=%d, want 404", rec.Code)
		}
	})
}

func TestViewerDBQueriesAndAutocomplete(t *testing.T) {
	conn := openTestDB(t)
	s := newTestServer(t, conn, true)

	t.Run("leader autocomplete", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/search/leaders?q=Bud+Oliver", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("search/leaders status=%d body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "Bud Oliver") {
			t.Errorf("expected Bud Oliver in suggestions:\n%s", rec.Body.String())
		}
	})

	t.Run("song autocomplete", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/search/songs?q=32t", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("search/songs status=%d body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "32t") {
			t.Errorf("expected 32t in song suggestions:\n%s", rec.Body.String())
		}
	})

	t.Run("most-led HTMX partial renders result cards", func(t *testing.T) {
		q := url.Values{"name": {"Bud Oliver"}, "limit": {"5"}}
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/app/viewer/op/most-led/run?%s", q.Encode()), nil)
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("most-led run status=%d body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, "<!DOCTYPE html>") {
			t.Errorf("HTMX run response must be a partial fragment")
		}
		if !strings.Contains(body, `id="results"`) || !strings.Contains(body, "Bud Oliver") || !strings.Contains(body, "ma-card") {
			t.Errorf("expected structured result cards:\n%s", body)
		}
	})

	t.Run("lyrics full page run", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/op/lyrics/run?song=32t", nil)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("lyrics run status=%d body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<!DOCTYPE html>") || !strings.Contains(body, "32t") {
			t.Errorf("expected full page with song 32t:\n%s", body)
		}
	})
}

func TestParseResultView(t *testing.T) {
	t.Parallel()
	raw := "Most led songs for **Bud Oliver**:\n\n📃 `32t  ` _Corinth_ (A Major): **12** times\n📃 `49t  ` *Old Hundred* (G Major): **9** times"
	h := &handlers{}
	rv := h.parseResultView("most-led", raw)
	if rv.Title != "Most led songs for Bud Oliver" {
		t.Errorf("Title = %q", rv.Title)
	}
	if rv.Count != 2 || len(rv.Cards) != 2 {
		t.Fatalf("expected 2 cards, got %d (%+v)", rv.Count, rv.Cards)
	}
	if strings.Contains(rv.Cards[0].Heading, "_") || !strings.Contains(rv.Cards[0].Heading, "Corinth") || rv.Cards[0].Detail != "12 times" {
		t.Errorf("unexpected card[0]: %+v", rv.Cards[0])
	}
}
