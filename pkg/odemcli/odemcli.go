package odemcli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/srv"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/logger"
	"github.com/tychoish/odem/pkg/release"
)

// ErrShowHelp may be returned by an intermediate command's Run method to
// delegate to confl's built-in help subcommand for that command path.
var ErrShowHelp = errors.New("show help")

// Aliaser is optionally implemented by command structs that accept subcommand
// name aliases (e.g. "tg" for "telegram").
type Aliaser interface {
	CommandAliases() map[string]string
}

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

// Run parses args against root (normalizing subcommand aliases and routing
// -h/-help/--help on command groups to confl's built-in help subcommand) and
// executes the selected Commander.
func Run(ctx context.Context, root confl.Commander, args []string, out io.Writer) error {
	if len(args) == 0 {
		args = []string{release.Name}
	}

	normArgs := make([]string, len(args))
	copy(normArgs, args)
	normArgs = preprocessArgs(root, normArgs)

	cmd, err := parseWithArgs(root, normArgs, out)
	if err != nil {
		return err
	}

	ctx = withLazyConfig(ctx, root)

	err = cmd.Run(ctx)
	if errors.Is(err, ErrShowHelp) {
		helpCmd, helpErr := parseWithArgs(root, append(normArgs, "help"), out)
		if helpErr != nil {
			return helpErr
		}
		return helpCmd.Run(ctx)
	}
	return err
}

func parseWithArgs(root confl.Commander, args []string, out io.Writer) (confl.Commander, error) {
	origArgs := os.Args
	origCL := flag.CommandLine
	os.Args = args
	flag.CommandLine = flag.NewFlagSet(args[0], flag.ContinueOnError)
	flag.CommandLine.SetOutput(out)
	defer func() {
		os.Args = origArgs
		flag.CommandLine = origCL
	}()

	return confl.ParseCommand(root)
}

// RunWithConfig resolves configuration from cfgFlags, applies mutate if
// non-nil, attaches the configuration to ctx, and invokes fn.
func RunWithConfig(
	ctx context.Context,
	cfgFlags []ConfigFlags,
	mutate func(*odem.Configuration),
	fn func(context.Context, *odem.Configuration) error,
) error {
	conf, err := ResolveConfig(cfgFlags...)
	if err != nil {
		return err
	}
	if mutate != nil {
		mutate(conf)
	}
	ctx = odem.WithConfiguration(ctx, conf)
	return fn(ctx, conf)
}

// RunWithDB resolves configuration, connects to the database, and invokes fn.
func RunWithDB(
	ctx context.Context,
	cfgFlags []ConfigFlags,
	mutate func(*odem.Configuration),
	fn func(context.Context, *db.Connection) error,
) error {
	return RunWithConfig(ctx, cfgFlags, mutate, func(ctx context.Context, _ *odem.Configuration) error {
		conn, err := db.Connect(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, conn)
	})
}

var timeTimeType = reflect.TypeFor[time.Time]()

// preprocessArgs walks args[1:] from root, rewriting any subcommand aliases in
// place and translating -h/-help/--help on commands that have subcommands into
// confl's built-in "help" subcommand.
func preprocessArgs(root any, args []string) []string {
	v := reflect.ValueOf(root)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	cutAt := walkArgs(v, args[1:])
	if cutAt >= 0 {
		return args[:1+cutAt]
	}
	return args
}

// walkArgs returns a positive slice length if a help flag was rewritten to
// "help" (and trailing tokens should be truncated at that point), or -1.
func walkArgs(v reflect.Value, args []string) int {
	if v.Kind() != reflect.Struct {
		return -1
	}

	flags := map[string]bool{}
	collectFlagsMeta(v, "", flags)

	cmds := map[string]reflect.Value{}
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		if name := f.Tag.Get("cmd"); name != "" && f.IsExported() {
			cmds[name] = v.Field(i)
		}
	}

	var aliases map[string]string
	if v.CanAddr() {
		if a, ok := v.Addr().Interface().(Aliaser); ok {
			aliases = a.CommandAliases()
		}
	}

	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			return -1
		}
		if len(tok) > 1 && tok[0] == '-' {
			stripped := strings.TrimPrefix(strings.TrimPrefix(tok, "-"), "-")
			name, _, hasEq := strings.Cut(stripped, "=")
			if len(cmds) > 0 && (name == "h" || name == "help") {
				args[i] = "help"
				return i + 1
			}
			if isBool, known := flags[name]; known && !isBool && !hasEq && i+1 < len(args) {
				i++
			}
			continue
		}

		if len(cmds) == 0 {
			return -1
		}
		if canonical, ok := aliases[tok]; ok {
			args[i] = canonical
			tok = canonical
		}
		sub, ok := cmds[tok]
		if !ok {
			return -1
		}
		if n := walkArgs(sub, args[i+1:]); n >= 0 {
			return i + 1 + n
		}
		return -1
	}

	return -1
}

func collectFlagsMeta(v reflect.Value, prefix string, out map[string]bool) {
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		fv := v.Field(i)
		if f.Tag.Get("cmd") != "" {
			continue
		}
		if fv.Kind() == reflect.Struct && fv.Type() != timeTimeType {
			if _, ok := fv.Addr().Interface().(flag.Value); !ok {
				nextPrefix := prefix
				if ns := f.Tag.Get("flag"); ns != "" && !f.Anonymous && f.IsExported() {
					nextPrefix = strut.JOIN.WithConcat().Strings(prefix, ns, ".")
				}
				collectFlagsMeta(fv, nextPrefix, out)
				continue
			}
		}
		name := f.Tag.Get("flag")
		if name == "" || !f.IsExported() {
			continue
		}
		isBool := fv.Kind() == reflect.Bool
		fullName := strut.JOIN.WithConcat().Strings(prefix, name)
		if isBool && isTrueDefault(f.Tag.Get("default")) {
			out[strut.JOIN.WithDash().Strings("no", fullName)] = true
			if s := f.Tag.Get("short"); s != "" {
				out[strut.JOIN.WithDash().Strings("no", s)] = true
			}
			continue
		}
		out[fullName] = isBool
		if s := f.Tag.Get("short"); s != "" {
			out[s] = isBool
		}
	}
}

func isTrueDefault(d string) bool {
	switch strings.ToLower(d) {
	case "true", "t", "yes", "y", "1":
		return true
	default:
		return false
	}
}
