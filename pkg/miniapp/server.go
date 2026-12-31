package miniapp

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tychoish/fun/fnx"
	"github.com/tychoish/fun/srv"
)

// DefaultListenAddr is the default standalone listen address for the Miniapp HTTP server.
const DefaultListenAddr = "127.0.0.1:8443"

// Config configures the reusable HTTP server independently of application settings.
type Config struct {
	BotToken    string
	ListenAddr  string
	AuthTTL     time.Duration
	DevMode     bool
	DevUserID   int64
	DevUsername string
	HTMXCDNURL  string
	LocalAssets bool
}

// Server mounts shared static assets, a health endpoint, and one or more Apps
// behind Telegram initData authentication.
type Server struct {
	listenAddr string
	handler    http.Handler
	apps       []AppInfo
}

// NewServer initializes templates for all provided apps once, builds the HTTP
// router with Telegram initData auth middleware on /app/{id}/, and returns a
// Server ready to mount via Handler() or run via Worker().
func NewServer(conf Config, apps ...App) (*Server, error) {

	var devUser *TelegramUser
	if conf.DevMode {
		devUser = &TelegramUser{
			ID:        cmp.Or(conf.DevUserID, int64(1)),
			FirstName: cmp.Or(conf.DevUsername, "Dev"),
			Username:  cmp.Or(conf.DevUsername, "dev"),
		}
	}

	authMW := AuthMiddleware(AuthConfig{
		BotToken: conf.BotToken,
		MaxAge:   cmp.Or(conf.AuthTTL, 24*time.Hour),
		DevMode:  conf.DevMode,
		DevUser:  devUser,
	})

	rootMux := http.NewServeMux()
	rootMux.Handle(StaticPrefix, StaticHandler())

	seen := make(map[string]struct{}, len(apps))
	appInfos := make([]AppInfo, 0, len(apps))

	for _, app := range apps {
		id := strings.TrimSpace(app.ID)
		if id == "" {
			return nil, errors.New("miniapp: app ID must not be empty")
		}
		if strings.ContainsAny(id, "/\\ ") {
			return nil, fmt.Errorf("miniapp: invalid app ID %q", id)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("miniapp: duplicate app ID %q", id)
		}
		seen[id] = struct{}{}

		basePath := fmt.Sprintf("/app/%s/", id)
		renderer, err := NewTemplateRenderer(app.Templates, RenderOptions{
			Title:       cmp.Or(app.Title, id),
			BasePath:    basePath,
			HTMXCDNURL:  conf.HTMXCDNURL,
			LocalAssets: conf.LocalAssets,
			DevMode:     conf.DevMode,
			FuncMap:     app.FuncMap,
		})
		if err != nil {
			return nil, fmt.Errorf("miniapp: init app %q: %w", id, err)
		}

		appMux := http.NewServeMux()
		if app.Static != nil {
			appMux.Handle("/static/", http.StripPrefix("/static/", http.FileServerFS(app.Static)))
		}

		router := &Router{
			appID:    id,
			basePath: basePath,
			mux:      appMux,
			renderer: renderer,
		}
		if app.Setup != nil {
			app.Setup(router)
		}

		prefixNoSlash := fmt.Sprintf("/app/%s", id)
		rootMux.Handle(prefixNoSlash, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			target := basePath
			if r.URL.RawQuery != "" {
				target = fmt.Sprintf("%s?%s", target, r.URL.RawQuery)
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}))
		rootMux.Handle(basePath, authMW(http.StripPrefix(prefixNoSlash, appMux)))

		appInfos = append(appInfos, AppInfo{
			ID:       id,
			Title:    cmp.Or(app.Title, id),
			BasePath: basePath,
		})
	}

	healthPayload := struct {
		Status string    `json:"status"`
		Apps   []AppInfo `json:"apps"`
	}{
		Status: "ok",
		Apps:   appInfos,
	}
	rootMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(healthPayload)
	})

	return &Server{
		listenAddr: cmp.Or(conf.ListenAddr, DefaultListenAddr),
		handler:    rootMux,
		apps:       appInfos,
	}, nil
}

// Handler returns the root http.Handler for mounting on a shared server or mux.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Worker returns an fnx.Worker running the standalone HTTP server via srv.HTTP.
func (s *Server) Worker() fnx.Worker {
	return srv.HTTP("miniapp",
		time.Minute,
		&http.Server{
			Addr:    s.listenAddr,
			Handler: s.handler,
		},
	).Worker()
}

// Apps returns metadata for all registered Mini Apps.
func (s *Server) Apps() []AppInfo {
	return slices.Clone(s.apps)
}
