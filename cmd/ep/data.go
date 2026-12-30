package ep

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/fnx"
	"github.com/tychoish/fun/wpa"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/mcpsrv"
	"github.com/tychoish/odem/pkg/miniapp"
	"github.com/tychoish/odem/pkg/miniapp/viewer"
	"github.com/tychoish/odem/pkg/navigator"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/reportui"
	"github.com/tychoish/odem/pkg/tgbot"
	"golang.org/x/sync/errgroup"
)

type MCPCmd struct {
	HTTP bool   `flag:"http" help:"call to start use the http service"`
	Addr string `flag:"addr" help:"address/interface to listen for requests (default: 127.0.0.1)"`
	Port int    `flag:"port" help:"set the port to run the http service on (default: 1844)"`
}

func (m *MCPCmd) Run(ctx context.Context) error {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conf.Runtime.RemoteMCP = m.HTTP
	conf.Services.Address = cmp.Or(m.Addr, conf.Services.Address, "127.0.0.1")
	conf.Services.Port = cmp.Or(m.Port, conf.Services.Port, 1844)

	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	return mcpsrv.New(conf, conn, dispatch.AllMinutesAppMCPHandlers()).Run(ctx)
}

type WebhookFlags struct {
	Enabled bool   `flag:"enabled" help:"enable webhook mode (default: long polling)"`
	URL     string `flag:"url" help:"public URL Telegram will call, e.g. https://bot.example.com:443/path (overrides config)"`
	Listen  string `flag:"listen" help:"local address to listen on for webhook updates, e.g. :8080 (default: port from webhook URL)"`
}

type TelegramFlags struct {
	MaxSelectionAttempts int `flag:"max-selection-attempts" help:"number of failed lookup attempts before aborting a selection (default: 3)"`
}

type TelegramCmd struct {
	Webhook  WebhookFlags  `flag:"webhook"`
	Telegram TelegramFlags `flag:"telegram"`
}

func (t *TelegramCmd) Run(ctx context.Context) error {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conf.Telegram.Webhook.Enabled = cmp.Or(t.Webhook.Enabled, conf.Telegram.Webhook.Enabled)
	conf.Telegram.Webhook.URL = cmp.Or(t.Webhook.URL, conf.Telegram.Webhook.URL)
	conf.Telegram.Webhook.Listen = cmp.Or(t.Webhook.Listen, conf.Telegram.Webhook.Listen)
	conf.Telegram.MaxSelectionAttempts = cmp.Or(t.Telegram.MaxSelectionAttempts, conf.Telegram.MaxSelectionAttempts)

	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	bot := tgbot.NewService(ctx, conf, conn)
	if !conf.Miniapp.Enabled {
		return runTelegramServices(ctx, bot.Start, nil)
	}
	app, err := miniapp.NewServer(conf, viewer.NewApp(conn))
	if err != nil {
		return err
	}
	return runTelegramServices(ctx, bot.Start, app.Worker())
}

// runTelegramServices stops both services when either exits, preserving the
// originating error while ignoring cancellation caused by peer shutdown.
func runTelegramServices(ctx context.Context, bot, app fnx.Worker) error {
	if app == nil {
		return bot(ctx)
	}
	group, groupCtx := errgroup.WithContext(ctx)
	groupCtx, cancel := context.WithCancel(groupCtx)
	defer cancel()
	run := func(worker fnx.Worker) func() error {
		return func() error {
			err := worker(groupCtx)
			if errors.Is(err, context.Canceled) && groupCtx.Err() != nil {
				return nil
			}
			defer cancel()
			return err
		}
	}
	group.Go(run(bot))
	group.Go(run(app))
	return group.Wait()
}

type NavigateCmd struct{}

func (n *NavigateCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	return navigator.New(conn).Run(ctx)
}

type FuzzyCmd struct {
	dispatch.ReportFlags
}

func (f *FuzzyCmd) Subcommands() []confl.SubcommandSpec { return dispatch.ReportSubcommands() }

func (f *FuzzyCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	if f.Name == "" {
		return dispatch.MinutesAppOpRetry.ReportDispatcher().Op(ctx, conn, nil)
	}
	return dispatch.MinutesAppOpRetry.ReportDispatcher().Op(ctx, conn, []string{f.Name})
}

type ReportCmd struct {
	dispatch.ReportFlags

	Generate ReportGenerateCmd `cmd:"generate" help:"render a report for a specific user, with interactive user selection"`
	Batch    ReportBatchCmd    `cmd:"batch" help:"render all configured reports"`
}

func (r *ReportCmd) Subcommands() []confl.SubcommandSpec { return dispatch.ReportSubcommands() }

func (r *ReportCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	return dispatch.MinutesAppOpRetry.ReportDispatcher().Report(ctx, conn, r.ToParams(nil))
}

type ReportGenerateCmd struct {
	dispatch.ReportFlags
	Args []string `narg:"rest"`
}

func (g *ReportGenerateCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	return reportui.Leader(ctx, conn, g.ToParams(g.Args))
}

type ReportBatchCmd struct{}

func (b *ReportBatchCmd) Run(ctx context.Context) error {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	path := filepath.Join(erc.Must(os.Getwd()), conf.Reports.BasePath)

	var ec erc.Collector
	var jobs dt.List[fnx.Worker]

	// There's only one batch right now, and there's no benefit to splitting it up rn.
	for batch := range slices.Values(conf.Reports.Batches) {
		jobs.Extend(reportui.LeaderJobs(conn, filepath.Join(batch.Name, path), batch.Leaders))
	}

	ec.Push(wpa.RunWithPool(jobs.IteratorFront(), wpa.WorkerGroupConfDefaults()).Run(ctx))

	return ec.Resolve()
}
