package odemcli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/srv"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/logger"
	"github.com/tychoish/odem/pkg/release"
)

type configCtxKey struct{}

type lazyConfig struct {
	once  sync.Once
	flags *ConfigFlags
	conf  *odem.Configuration
	err   error
}

func withLazyConfig(ctx context.Context, root confl.Commander) context.Context {
	var flags *ConfigFlags
	if p, ok := root.(configFlagProvider); ok {
		flags = p.configFlags()
	}
	return context.WithValue(ctx, configCtxKey{}, &lazyConfig{flags: flags})
}

// Config resolves the configuration once on demand using the root command's
// ConfigFlags and attaches it to the returned context.
func Config(ctx context.Context) (context.Context, *odem.Configuration, error) {
	lc, ok := ctx.Value(configCtxKey{}).(*lazyConfig)
	if !ok || lc == nil {
		return ctx, nil, errors.New("odemcli: configuration resolver not attached to context")
	}
	lc.once.Do(func() {
		if lc.flags != nil {
			lc.conf, lc.err = ResolveConfig(*lc.flags)
		} else {
			lc.conf, lc.err = ResolveConfig()
		}
	})
	if lc.err != nil {
		return ctx, nil, lc.err
	}
	return odem.WithConfiguration(ctx, lc.conf), lc.conf, nil
}

// Main runs root with signal handling, logging, service orchestration, and
// cleanup, exiting with status 1 on error.
func Main(root confl.Commander) {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()

	ctx = srv.SetShutdownSignal(ctx)
	ctx = srv.WithOrchestrator(ctx)
	ctx = srv.WithCleanup(ctx)
	ctx = srv.SetBaseContext(ctx)
	ctx = logger.Setup(ctx)

	err := Run(ctx, root, os.Args, os.Stderr)

	if srv.HasShutdownSignal(ctx) {
		srv.GetShutdownSignal(ctx)()
	}
	if srv.HasOrchestrator(ctx) {
		err = erc.Join(err, srv.GetOrchestrator(ctx).Wait())
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// Run parses args against root using confl.ParseCommandArgs and executes the
// selected Commander, writing usage output to out.
func Run(ctx context.Context, root confl.Commander, args []string, out io.Writer) error {
	if len(args) == 0 {
		args = []string{release.Name}
	}

	fs := newFlagSet(args[0], out)
	cmd, err := confl.ParseCommandArgs(fs, root, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	if b, ok := root.(interface{ BindReportOps() }); ok {
		b.BindReportOps()
	}

	ctx = withLazyConfig(ctx, root)

	err = cmd.Run(ctx)
	if errors.Is(err, flag.ErrHelp) {
		helpFS := newFlagSet(args[0], out)
		helpArgs := append(slices.Clone(args[1:]), "--help")
		_, helpErr := confl.ParseCommandArgs(helpFS, root, helpArgs)
		if errors.Is(helpErr, flag.ErrHelp) {
			return nil
		}
		return helpErr
	}
	return err
}

func newFlagSet(name string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	return fs
}
