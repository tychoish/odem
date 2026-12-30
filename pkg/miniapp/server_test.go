package miniapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tychoish/odem"
)

func TestServerMultiAppRoutingAndAuth(t *testing.T) {
	t.Parallel()

	const token = "123456:SERVER_TEST_TOKEN"
	conf := &odem.Configuration{}
	conf.Telegram.BotToken = token
	conf.Miniapp.AuthTTL = time.Hour

	alphaFS := fstest.MapFS{
		"templates/home.html": &fstest.MapFile{
			Data: []byte(`{{define "content"}}<p>alpha:{{.}}</p>{{end}}`),
		},
	}
	betaFS := fstest.MapFS{
		"templates/home.html": &fstest.MapFile{
			Data: []byte(`{{define "content"}}<p>beta:{{.}}</p>{{end}}`),
		},
	}

	s, err := NewServer(conf,
		App{
			ID:        "alpha",
			Title:     "Alpha App",
			Templates: alphaFS,
			Setup: func(r *Router) {
				r.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					_ = r.Renderer().RenderPage(w, req, "home.html", r.AppID())
				}))
			},
		},
		App{
			ID:        "beta",
			Title:     "Beta App",
			Templates: betaFS,
			Setup: func(r *Router) {
				r.Handle("GET /item/{id}", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					_ = r.Renderer().RenderPage(w, req, "home.html", req.PathValue("id"))
				}))
			},
		},
	)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	if got := s.Apps(); len(got) != 2 || got[0].ID != "alpha" || got[1].ID != "beta" {
		t.Fatalf("unexpected Apps(): %+v", got)
	}

	t.Run("healthz is unauthenticated", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /healthz status=%d, want 200", rec.Code)
		}
		var body struct {
			Status string    `json:"status"`
			Apps   []AppInfo `json:"apps"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode healthz: %v", err)
		}
		if body.Status != "ok" || len(body.Apps) != 2 {
			t.Fatalf("unexpected healthz body: %+v", body)
		}
	})

	t.Run("static assets are unauthenticated", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/miniapp/miniapp.css", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET static status=%d, want 200", rec.Code)
		}
	})

	t.Run("app route requires auth", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/alpha/", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET /app/alpha/ without auth status=%d, want 401", rec.Code)
		}
	})

	t.Run("app routes serve authenticated requests", func(t *testing.T) {
		t.Parallel()
		userJSON, _ := json.Marshal(TelegramUser{ID: 10, FirstName: "Test", Username: "tester"})
		initData := signTestInitData(t, token, map[string]string{
			"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
			"user":      string(userJSON),
		})

		req := httptest.NewRequest(http.MethodGet, "/app/alpha/", nil)
		req.Header.Set(InitDataHeader, initData)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<p>alpha:alpha</p>") {
			t.Fatalf("GET /app/alpha/ status=%d body=%s", rec.Code, rec.Body.String())
		}

		req2 := httptest.NewRequest(http.MethodGet, "/app/beta/item/42", nil)
		req2.Header.Set(InitDataHeader, initData)
		req2.Header.Set("HX-Request", "true")
		rec2 := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusOK || rec2.Body.String() != "<p>beta:42</p>" {
			t.Fatalf("GET /app/beta/item/42 status=%d body=%q", rec2.Code, rec2.Body.String())
		}
	})

	t.Run("duplicate app ID rejected", func(t *testing.T) {
		t.Parallel()
		_, err := NewServer(conf,
			App{ID: "dup", Templates: alphaFS},
			App{ID: "dup", Templates: betaFS},
		)
		if err == nil {
			t.Fatal("expected error for duplicate app ID")
		}
	})
}

func TestServerWorkerGracefulShutdown(t *testing.T) {
	t.Parallel()

	// Reserve an ephemeral port briefly to get a free address.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	conf := &odem.Configuration{}
	conf.Miniapp.ListenAddr = addr
	conf.Miniapp.DevMode = true

	s, err := NewServer(conf)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Worker()(ctx)
	}()

	// Poll /healthz until listening.
	client := &http.Client{Timeout: time.Second}
	var ready bool
	for range 40 {
		resp, err := client.Get(fmt.Sprintf("http://%s/healthz", addr))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ready {
		cancel()
		t.Fatalf("server worker did not become ready on %s", addr)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("worker returned unexpected error on shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not shut down within 5s")
	}
}
