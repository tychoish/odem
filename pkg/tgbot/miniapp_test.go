package tgbot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/miniapp"
)

func TestAppsCommandDispatchAndMenuButton(t *testing.T) {
	t.Parallel()

	type requestCapture struct{ path, query, body string }
	captures := make(chan requestCapture, 2)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		captures <- requestCapture{r.URL.Path, r.URL.RawQuery, r.Form.Encode()}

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
		API:    etron.CustomAPI(fmt.Sprintf("%s/bot_test/", srv.URL), "_test"),
		conf:   conf,
		off:    &off,
	}
	b.resetState()

	next := b.dispatchMessage("/apps")
	if next == nil {
		t.Fatal("expected non-nil next state")
	}

	first := <-captures
	gotPath, gotQuery, gotBody := first.path, first.query, first.body

	if !strings.HasSuffix(gotPath, "/sendMessage") {
		t.Errorf("expected sendMessage call, got path %q", gotPath)
	}
	combined := strings.Join([]string{gotQuery, gotBody}, "&")
	if !strings.Contains(combined, "mini.example.com") || !strings.Contains(combined, "web_app") {
		t.Errorf("expected WebApp inline keyboard payload, got query=%q body=%q", gotQuery, gotBody)
	}

	if err := b.SetAppMenuButton(miniapp.Link{ID: "viewer", Title: "Minutes Viewer"}); err != nil {
		t.Fatalf("SetAppMenuButton failed: %v", err)
	}

	second := <-captures
	gotPath, gotQuery = second.path, second.query

	if !strings.HasSuffix(gotPath, "/setChatMenuButton") {
		t.Errorf("expected setChatMenuButton call, got path %q", gotPath)
	}
	if !strings.Contains(gotQuery, "web_app") || !strings.Contains(gotQuery, "mini.example.com") {
		t.Errorf("expected web_app menu button query, got %q", gotQuery)
	}
}
