package miniapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// InitDataHeader is the HTTP header carrying Telegram WebApp initData on
// HTMX and fetch requests.
const InitDataHeader = "X-Telegram-Init-Data"

// TelegramUser represents the authenticated Telegram user extracted from
// WebApp initData (or synthesized in DevMode).
type TelegramUser struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name,omitempty"`
	Username     string `json:"username,omitempty"`
	LanguageCode string `json:"language_code,omitempty"`
	IsPremium    bool   `json:"is_premium,omitempty"`
}

// InitData holds the verified contents of a Telegram WebApp initData payload.
type InitData struct {
	User       *TelegramUser
	QueryID    string
	AuthDate   time.Time
	StartParam string
	Hash       string
	Raw        string
	Values     url.Values
}

// AuthConfig configures AuthMiddleware.
type AuthConfig struct {
	BotToken string
	MaxAge   time.Duration
	DevMode  bool
	DevUser  *TelegramUser
	Now      func() time.Time
}

type userContextKey struct{}
type initDataContextKey struct{}

// UserFromContext returns the authenticated TelegramUser stored in ctx.
func UserFromContext(ctx context.Context) (*TelegramUser, bool) {
	u, ok := ctx.Value(userContextKey{}).(*TelegramUser)
	return u, ok && u != nil
}

// InitDataFromContext returns the validated InitData stored in ctx.
func InitDataFromContext(ctx context.Context) (*InitData, bool) {
	d, ok := ctx.Value(initDataContextKey{}).(*InitData)
	return d, ok && d != nil
}

// ValidateInitData verifies a Telegram WebApp initData query string using
// HMAC-SHA256 with the "WebAppData" secret key derivation and enforces maxAge
// against now when maxAge > 0.
func ValidateInitData(raw, botToken string, maxAge time.Duration, now time.Time) (*InitData, error) {
	if raw == "" {
		return nil, errors.New("miniapp: empty initData")
	}
	if botToken == "" {
		return nil, errors.New("miniapp: bot token is required for initData validation")
	}

	vals, err := url.ParseQuery(raw)
	if err != nil {
		return nil, fmt.Errorf("miniapp: parse initData: %w", err)
	}

	hashHex := vals.Get("hash")
	if hashHex == "" {
		return nil, errors.New("miniapp: missing hash in initData")
	}
	gotHash, err := hex.DecodeString(hashHex)
	if err != nil {
		return nil, fmt.Errorf("miniapp: invalid hash encoding: %w", err)
	}

	keys := make([]string, 0, len(vals))
	for k := range vals {
		if k == "hash" {
			continue
		}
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
		sb.WriteString(vals.Get(k))
	}

	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(botToken))
	secret := secretMAC.Sum(nil)

	checkMAC := hmac.New(sha256.New, secret)
	checkMAC.Write([]byte(sb.String()))
	expectedHash := checkMAC.Sum(nil)

	if !hmac.Equal(gotHash, expectedHash) {
		return nil, errors.New("miniapp: invalid initData signature")
	}

	authDateRaw := vals.Get("auth_date")
	if authDateRaw == "" {
		return nil, errors.New("miniapp: missing auth_date in initData")
	}
	authUnix, err := strconv.ParseInt(authDateRaw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("miniapp: invalid auth_date: %w", err)
	}
	authDate := time.Unix(authUnix, 0).UTC()

	if maxAge > 0 {
		if now.Sub(authDate) > maxAge {
			return nil, errors.New("miniapp: initData expired")
		}
		if authDate.After(now.Add(time.Minute)) {
			return nil, errors.New("miniapp: initData auth_date is in the future")
		}
	}

	data := &InitData{
		QueryID:    vals.Get("query_id"),
		AuthDate:   authDate,
		StartParam: vals.Get("start_param"),
		Hash:       hashHex,
		Raw:        raw,
		Values:     vals,
	}

	if userJSON := vals.Get("user"); userJSON != "" {
		var u TelegramUser
		if err := json.Unmarshal([]byte(userJSON), &u); err != nil {
			return nil, fmt.Errorf("miniapp: invalid user JSON in initData: %w", err)
		}
		data.User = &u
	}

	return data, nil
}

// AuthMiddleware returns HTTP middleware that validates Telegram initData from
// the X-Telegram-Init-Data header or the initData query parameter. When
// cfg.DevMode is true and no initData is supplied, requests proceed as
// cfg.DevUser (or a default local developer user).
func AuthMiddleware(cfg AuthConfig) func(http.Handler) http.Handler {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	maxAge := cfg.MaxAge
	if maxAge == 0 {
		maxAge = 24 * time.Hour
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Header.Get(InitDataHeader)
			if raw == "" {
				raw = r.URL.Query().Get("initData")
			}

			now := nowFn().UTC()
			if raw != "" {
				data, err := ValidateInitData(raw, cfg.BotToken, maxAge, now)
				if err != nil {
					http.Error(w, fmt.Sprintf("unauthorized: %s", err), http.StatusUnauthorized)
					return
				}
				ctx := context.WithValue(r.Context(), initDataContextKey{}, data)
				if data.User != nil {
					ctx = context.WithValue(ctx, userContextKey{}, data.User)
				}
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			if cfg.DevMode {
				devUser := cfg.DevUser
				if devUser == nil {
					devUser = &TelegramUser{
						ID:        1,
						FirstName: "Dev",
						Username:  "dev",
					}
				}
				data := &InitData{
					User:     devUser,
					AuthDate: now,
				}
				ctx := context.WithValue(r.Context(), initDataContextKey{}, data)
				ctx = context.WithValue(ctx, userContextKey{}, devUser)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			http.Error(w, "unauthorized: missing Telegram initData", http.StatusUnauthorized)
		})
	}
}
