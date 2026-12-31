package ep

import (
	"cmp"
	"context"
	"time"

	"github.com/tychoish/grip"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/miniapp"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/viewer"
)

// MiniappCmd runs the standalone Telegram Mini App HTTP server.
type MiniappCmd struct {
	Listen      string        `flag:"listen" help:"address to listen on for Miniapp HTTP requests (default: 127.0.0.1:8443)"`
	BaseURL     string        `flag:"base-url" help:"public HTTPS base URL used by Telegram WebApp links"`
	AuthTTL     time.Duration `flag:"auth-ttl" help:"maximum age accepted for Telegram initData (default: 24h)"`
	Dev         bool          `flag:"dev" help:"enable local dev mode (bypasses initData auth and serves vendored HTMX)"`
	DevUserID   int64         `flag:"dev-user-id" help:"synthetic Telegram user ID used in --dev mode"`
	DevUsername string        `flag:"dev-username" help:"synthetic Telegram username used in --dev mode"`
	HTMXCDNURL  string        `flag:"htmx-cdn-url" help:"CDN URL for HTMX when local assets are disabled"`
	LocalAssets bool          `flag:"local-assets" help:"serve vendored embedded htmx.min.js instead of CDN"`
}

func (m *MiniappCmd) Run(ctx context.Context) error {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}

	conf.Miniapp.ListenAddr = cmp.Or(m.Listen, conf.Miniapp.ListenAddr, miniapp.DefaultListenAddr)
	conf.Miniapp.BaseURL = cmp.Or(m.BaseURL, conf.Miniapp.BaseURL)
	if m.AuthTTL > 0 {
		conf.Miniapp.AuthTTL = m.AuthTTL
	}
	conf.Miniapp.DevMode = conf.Miniapp.DevMode || m.Dev
	conf.Miniapp.DevUserID = cmp.Or(m.DevUserID, conf.Miniapp.DevUserID)
	conf.Miniapp.DevUsername = cmp.Or(m.DevUsername, conf.Miniapp.DevUsername)
	conf.Miniapp.HTMXCDNURL = cmp.Or(m.HTMXCDNURL, conf.Miniapp.HTMXCDNURL)
	conf.Miniapp.LocalAssets = conf.Miniapp.LocalAssets || m.LocalAssets

	if !conf.Miniapp.DevMode && conf.Telegram.BotToken == "" {
		grip.Warning("miniapp started without telegram.bot_token and without --dev; /app/ requests will return 401")
	}

	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}

	srv, err := miniapp.NewServer(miniappConfig(conf), viewer.NewApp(conn))
	if err != nil {
		return err
	}

	grip.Info(grip.KV("op", "miniapp server starting").
		KV("listen", conf.Miniapp.ListenAddr).
		KV("dev_mode", conf.Miniapp.DevMode).
		KV("local_assets", conf.Miniapp.LocalAssets || conf.Miniapp.DevMode))

	return srv.Worker()(ctx)
}

// miniappConfig maps Odem settings at the application composition boundary.
func miniappConfig(conf *odem.Configuration) miniapp.Config {
	return miniapp.Config{
		BotToken:    conf.Telegram.BotToken,
		ListenAddr:  conf.Miniapp.ListenAddr,
		AuthTTL:     conf.Miniapp.AuthTTL,
		DevMode:     conf.Miniapp.DevMode,
		DevUserID:   conf.Miniapp.DevUserID,
		DevUsername: conf.Miniapp.DevUsername,
		HTMXCDNURL:  conf.Miniapp.HTMXCDNURL,
		LocalAssets: conf.Miniapp.LocalAssets,
	}
}
