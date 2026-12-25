package miniapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticHandlerServesEmbeddedAssets(t *testing.T) {
	t.Parallel()

	h := StaticHandler()
	tests := []struct {
		path        string
		wantCT      string
		wantContain string
	}{
		{StaticPrefix + "htmx.min.js", "javascript", "htmx"},
		{StaticPrefix + "miniapp.css", "text/css", "--tg-theme-bg-color"},
		{StaticPrefix + "miniapp.js", "javascript", "X-Telegram-Init-Data"},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status=%d, want 200", tc.path, rec.Code)
			}
			ct := strings.ToLower(rec.Header().Get("Content-Type"))
			if !strings.Contains(ct, tc.wantCT) {
				t.Errorf("GET %s Content-Type=%q, want substring %q", tc.path, ct, tc.wantCT)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.wantContain) {
				t.Errorf("GET %s body missing %q", tc.path, tc.wantContain)
			}
			if tc.path == StaticPrefix+"htmx.min.js" && len(body) > 1 && body[0] == 0x1f && body[1] == 0x8b {
				t.Errorf("htmx.min.js must not be gzipped")
			}
		})
	}
}
