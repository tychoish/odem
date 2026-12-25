package tgbot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/odem"
)

func TestWebAppButtonAndMenuButton(t *testing.T) {
	t.Parallel()

	btn := WebAppButton("Open Viewer", "https://odem.example.com/", "viewer", "op/most-led")
	if btn.Text != "Open Viewer" {
		t.Errorf("Text = %q, want Open Viewer", btn.Text)
	}
	if btn.WebApp == nil || btn.WebApp.URL != "https://odem.example.com/app/viewer/op/most-led" {
		t.Fatalf("unexpected WebApp: %+v", btn.WebApp)
	}

	rootBtn := WebAppButton("Viewer", "https://odem.example.com", "viewer", "")
	if rootBtn.WebApp == nil || rootBtn.WebApp.URL != "https://odem.example.com/app/viewer/" {
		t.Fatalf("unexpected root WebApp: %+v", rootBtn.WebApp)
	}

	mb := MenuButtonForApp("Odem Apps", "https://odem.example.com", "viewer", "")
	if mb.Type != etron.MenuButtonTypeWebApp {
		t.Errorf("MenuButton.Type = %q, want %q", mb.Type, etron.MenuButtonTypeWebApp)
	}
	if mb.Text != "Odem Apps" || mb.WebApp == nil || mb.WebApp.URL != "https://odem.example.com/app/viewer/" {
		t.Fatalf("unexpected MenuButton: %+v", mb)
	}
}

func TestAppsCommandDispatchAndMenuButton(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var capturedPath string
	var capturedBody string
	var capturedQuery string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		_ = r.ParseForm()
		capturedBody = r.Form.Encode()
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/setChatMenuButton") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": true,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     true,
			"result": map[string]any{"message_id": 7, "id": 7},
		})
	}))
	t.Cleanup(srv.Close)

	conf := &odem.Configuration{}
	conf.Miniapp.Enabled = true
	conf.Miniapp.BaseURL = "https://mini.example.com"

	var off atomic.Bool
	b := &bot{
		chatID: 12345,
		API:    etron.CustomAPI(srv.URL+"/bot_test/", "_test"),
		conf:   conf,
		off:    &off,
	}
	b.resetState()

	next := b.dispatchMessage("/apps")
	if next == nil {
		t.Fatal("expected non-nil next state")
	}

	mu.Lock()
	gotPath, gotQuery, gotBody := capturedPath, capturedQuery, capturedBody
	mu.Unlock()

	if !strings.HasSuffix(gotPath, "/sendMessage") {
		t.Errorf("expected sendMessage call, got path %q", gotPath)
	}
	combined := gotQuery + "&" + gotBody
	if !strings.Contains(combined, "mini.example.com") || !strings.Contains(combined, "web_app") {
		t.Errorf("expected WebApp inline keyboard payload, got query=%q body=%q", gotQuery, gotBody)
	}

	if err := b.SetAppMenuButton(MiniappLink{ID: "viewer", Title: "Minutes Viewer"}); err != nil {
		t.Fatalf("SetAppMenuButton failed: %v", err)
	}

	mu.Lock()
	gotPath, gotQuery = capturedPath, capturedQuery
	mu.Unlock()

	if !strings.HasSuffix(gotPath, "/setChatMenuButton") {
		t.Errorf("expected setChatMenuButton call, got path %q", gotPath)
	}
	if !strings.Contains(gotQuery, "web_app") || !strings.Contains(gotQuery, "mini.example.com") {
		t.Errorf("expected web_app menu button query, got %q", gotQuery)
	}
}
