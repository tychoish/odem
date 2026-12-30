package miniapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signTestInitData(t *testing.T, botToken string, params map[string]string) string {
	t.Helper()
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(params[k])
	}

	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(botToken))
	secret := secretMAC.Sum(nil)

	checkMAC := hmac.New(sha256.New, secret)
	checkMAC.Write([]byte(sb.String()))
	hash := hex.EncodeToString(checkMAC.Sum(nil))

	vals := url.Values{}
	for k, v := range params {
		vals.Set(k, v)
	}
	vals.Set("hash", hash)
	return vals.Encode()
}

func TestValidateInitData(t *testing.T) {
	t.Parallel()

	const token = "123456:TEST_BOT_TOKEN"
	now := time.Unix(1700000000, 0).UTC()
	userJSON, err := json.Marshal(TelegramUser{ID: 99, FirstName: "Alice", Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	validRaw := signTestInitData(t, token, map[string]string{
		"auth_date":   strconv.FormatInt(now.Add(-5*time.Minute).Unix(), 10),
		"query_id":    "AAHdF6IQAAAAAN0XohDhrOrc",
		"start_param": "viewer",
		"user":        string(userJSON),
	})

	t.Run("valid vector", func(t *testing.T) {
		t.Parallel()
		got, err := ValidateInitData(validRaw, token, time.Hour, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.User == nil || got.User.ID != 99 || got.User.Username != "alice" {
			t.Fatalf("unexpected user: %+v", got.User)
		}
		if got.StartParam != "viewer" {
			t.Errorf("StartParam = %q, want viewer", got.StartParam)
		}
	})

	t.Run("tampered hash rejected", func(t *testing.T) {
		t.Parallel()
		bad := strings.Replace(validRaw, "viewer", "other", 1)
		if _, err := ValidateInitData(bad, token, time.Hour, now); err == nil {
			t.Fatal("expected error for tampered payload")
		}
	})

	t.Run("wrong token rejected", func(t *testing.T) {
		t.Parallel()
		if _, err := ValidateInitData(validRaw, "999999:OTHER_TOKEN", time.Hour, now); err == nil {
			t.Fatal("expected error for wrong bot token")
		}
	})

	t.Run("expired auth_date rejected", func(t *testing.T) {
		t.Parallel()
		expired := signTestInitData(t, token, map[string]string{
			"auth_date": strconv.FormatInt(now.Add(-2*time.Hour).Unix(), 10),
			"user":      string(userJSON),
		})
		if _, err := ValidateInitData(expired, token, time.Hour, now); err == nil {
			t.Fatal("expected error for expired initData")
		}
	})

	t.Run("missing hash rejected", func(t *testing.T) {
		t.Parallel()
		if _, err := ValidateInitData("auth_date=1700000000", token, time.Hour, now); err == nil {
			t.Fatal("expected error for missing hash")
		}
	})

	t.Run("missing auth_date rejected", func(t *testing.T) {
		t.Parallel()
		noDate := signTestInitData(t, token, map[string]string{"query_id": "abc"})
		if _, err := ValidateInitData(noDate, token, time.Hour, now); err == nil {
			t.Fatal("expected error for missing auth_date")
		}
	})

	t.Run("future auth_date rejected", func(t *testing.T) {
		t.Parallel()
		future := signTestInitData(t, token, map[string]string{
			"auth_date": strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10),
		})
		if _, err := ValidateInitData(future, token, time.Hour, now); err == nil {
			t.Fatal("expected error for future auth_date")
		}
	})
}

func TestAuthMiddleware(t *testing.T) {
	t.Parallel()

	const token = "123456:TEST_BOT_TOKEN"
	now := time.Unix(1700000000, 0).UTC()
	userJSON, _ := json.Marshal(TelegramUser{ID: 7, FirstName: "Bob", Username: "bob"})
	validRaw := signTestInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"user":      string(userJSON),
	})

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok {
			http.Error(w, "no user in context", http.StatusInternalServerError)
			return
		}
		if _, ok := InitDataFromContext(r.Context()); !ok {
			http.Error(w, "no initData in context", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(u.Username))
	})

	t.Run("header auth succeeds", func(t *testing.T) {
		t.Parallel()
		mw := AuthMiddleware(AuthConfig{BotToken: token, MaxAge: time.Hour, Now: func() time.Time { return now }})
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/", nil)
		req.Header.Set(InitDataHeader, validRaw)
		rec := httptest.NewRecorder()
		mw(next).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "bob" {
			t.Fatalf("got status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("query param fallback succeeds", func(t *testing.T) {
		t.Parallel()
		mw := AuthMiddleware(AuthConfig{BotToken: token, MaxAge: time.Hour, Now: func() time.Time { return now }})
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/app/viewer/?initData=%s", url.QueryEscape(validRaw)), nil)
		rec := httptest.NewRecorder()
		mw(next).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "bob" {
			t.Fatalf("got status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing auth returns 401", func(t *testing.T) {
		t.Parallel()
		mw := AuthMiddleware(AuthConfig{BotToken: token, MaxAge: time.Hour, Now: func() time.Time { return now }})
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/", nil)
		rec := httptest.NewRecorder()
		mw(next).ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("got status=%d, want 401", rec.Code)
		}
	})

	t.Run("dev mode bypass injects dev user", func(t *testing.T) {
		t.Parallel()
		mw := AuthMiddleware(AuthConfig{
			BotToken: token,
			DevMode:  true,
			DevUser:  &TelegramUser{ID: 42, FirstName: "Dev", Username: "localdev"},
			Now:      func() time.Time { return now },
		})
		req := httptest.NewRequest(http.MethodGet, "/app/viewer/", nil)
		rec := httptest.NewRecorder()
		mw(next).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "localdev" {
			t.Fatalf("got status=%d body=%q", rec.Code, rec.Body.String())
		}
	})
}
