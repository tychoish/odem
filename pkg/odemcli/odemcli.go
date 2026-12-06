package odemcli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/srv"
	"github.com/tychoish/grip"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/logger"
	"github.com/tychoish/odem/pkg/release"
)

// Aliaser is optionally implemented by command structs that accept subcommand
// name aliases (e.g. "tg" for "telegram").
type Aliaser interface {
	CommandAliases() map[string]string
}

type cancelCtxKey struct{}
type outputCtxKey struct{}

// UsageWriter returns the writer configured for usage output in ctx, defaulting
// to os.Stderr.
func UsageWriter(ctx context.Context) io.Writer {
	if w, ok := ctx.Value(outputCtxKey{}).(io.Writer); ok && w != nil {
		return w
	}
	return os.Stderr
}

func withCanceler(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	return context.WithValue(ctx, cancelCtxKey{}, cancel)
}

func GetCanceler(ctx context.Context) context.CancelFunc {
	return ctx.Value(cancelCtxKey{}).(context.CancelFunc)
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
	ctx = withCanceler(ctx)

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

// Run parses args against root (normalizing subcommand aliases and handling
// subcommand help output) and executes the selected Commander.
func Run(ctx context.Context, root confl.Commander, args []string, out io.Writer) error {
	if len(args) == 0 {
		args = []string{release.Name}
	}

	normArgs := make([]string, len(args))
	copy(normArgs, args)

	if helpTarget, helpName, handled := preprocessArgs(root, normArgs[1:], filepath.Base(args[0])); handled {
		PrintUsage(out, helpName, helpTarget)
		return nil
	}

	origArgs := os.Args
	origCL := flag.CommandLine
	os.Args = normArgs
	flag.CommandLine = flag.NewFlagSet(normArgs[0], flag.ContinueOnError)
	flag.CommandLine.SetOutput(out)
	defer func() {
		os.Args = origArgs
		flag.CommandLine = origCL
	}()

	cmd, err := confl.ParseCommand(root)
	if err != nil {
		if errors.Is(err, confl.ErrDispatchNoSelection) {
			PrintUsage(out, filepath.Base(args[0]), root)
			return nil
		}
		return err
	}

	ctx = context.WithValue(ctx, outputCtxKey{}, out)
	return cmd.Run(ctx)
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

// WorkerWithTiming wraps op to log its execution duration.
func WorkerWithTiming(name string, op func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		startAt := time.Now()
		defer func() { grip.Info(grip.KV("name", name).KV("duration", time.Since(startAt))) }()
		return op(ctx)
	}
}

var timeTimeType = reflect.TypeFor[time.Time]()

// preprocessArgs walks args from root, rewriting any subcommand aliases in-place
// and detecting -h/-help/--help on subcommands (depth >= 1) so subcommand help
// can include nested subcommands.
func preprocessArgs(root any, args []string, progName string) (any, string, bool) {
	v := reflect.ValueOf(root)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	return walkArgs(v, args, progName, 0)
}

func walkArgs(v reflect.Value, args []string, path string, depth int) (any, string, bool) {
	if v.Kind() != reflect.Struct {
		return nil, "", false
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
			return nil, "", false
		}
		if len(tok) > 1 && tok[0] == '-' {
			stripped := strings.TrimPrefix(strings.TrimPrefix(tok, "-"), "-")
			name, _, hasEq := strings.Cut(stripped, "=")
			if name == "h" || name == "help" {
				return v.Addr().Interface(), path, true
			}
			if isBool, known := flags[name]; known && !isBool && !hasEq && i+1 < len(args) {
				i++
			}
			continue
		}

		if len(cmds) == 0 {
			return nil, "", false
		}
		if canonical, ok := aliases[tok]; ok {
			args[i] = canonical
			tok = canonical
		}
		sub, ok := cmds[tok]
		if !ok {
			return nil, "", false
		}
		return walkArgs(sub, args[i+1:], path+" "+tok, depth+1)
	}

	return nil, "", false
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
					nextPrefix = prefix + ns + "."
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
		fullName := prefix + name
		if isBool && isTrueDefault(f.Tag.Get("default")) {
			out["no-"+fullName] = true
			if s := f.Tag.Get("short"); s != "" {
				out["no-"+s] = true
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

type usageFlag struct {
	name     string
	short    string
	typeName string
	help     string
	def      string
	required bool
}

type usageCmd struct {
	name string
	help string
}

// PrintUsage writes flags and subcommands for target to w.
func PrintUsage(w io.Writer, name string, target any) {
	v := reflect.ValueOf(target)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}

	var flags []usageFlag
	collectUsageFlags(v, "", &flags)

	var cmds []usageCmd
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		if cname := f.Tag.Get("cmd"); cname != "" && f.IsExported() {
			cmds = append(cmds, usageCmd{name: cname, help: f.Tag.Get("help")})
		}
	}

	fmt.Fprintf(w, "Usage of %s:\n", cmp.Or(name, release.Name))
	for _, fl := range flags {
		if fl.short != "" {
			if fl.typeName != "" {
				fmt.Fprintf(w, "  -%s %s\n    \tshort for -%s\n", fl.short, fl.typeName, fl.name)
			} else {
				fmt.Fprintf(w, "  -%s\n    \tshort for -%s\n", fl.short, fl.name)
			}
		}
		var header strings.Builder
		header.WriteString("  -")
		header.WriteString(fl.name)
		if fl.typeName != "" {
			header.WriteByte(' ')
			header.WriteString(fl.typeName)
		}
		fmt.Fprintln(w, header.String())
		if fl.help != "" || fl.def != "" || fl.required {
			var desc strings.Builder
			desc.WriteString(fl.help)
			if fl.required {
				if desc.Len() > 0 {
					desc.WriteByte(' ')
				}
				desc.WriteString("(required)")
			}
			if fl.def != "" {
				if desc.Len() > 0 {
					desc.WriteByte(' ')
				}
				fmt.Fprintf(&desc, "(default %q)", fl.def)
			}
			fmt.Fprintf(w, "    \t%s\n", desc.String())
		}
	}

	if len(cmds) > 0 {
		fmt.Fprintf(w, "\nSubcommands:\n")
		for _, c := range cmds {
			if c.help != "" {
				fmt.Fprintf(w, "  %-22s %s\n", c.name, c.help)
			} else {
				fmt.Fprintf(w, "  %s\n", c.name)
			}
		}
	}
}

func collectUsageFlags(v reflect.Value, prefix string, out *[]usageFlag) {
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
					nextPrefix = prefix + ns + "."
				}
				collectUsageFlags(fv, nextPrefix, out)
				continue
			}
		}
		name := f.Tag.Get("flag")
		if name == "" || !f.IsExported() {
			continue
		}
		typeName := "value"
		switch fv.Kind() {
		case reflect.Bool:
			typeName = ""
		case reflect.String:
			typeName = "string"
		case reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint64:
			typeName = "int"
		case reflect.Float64, reflect.Float32:
			typeName = "float"
		case reflect.Slice:
			typeName = "list"
		}
		*out = append(*out, usageFlag{
			name:     prefix + name,
			short:    f.Tag.Get("short"),
			typeName: typeName,
			help:     f.Tag.Get("help"),
			def:      f.Tag.Get("default"),
			required: f.Tag.Get("required") == "true",
		})
	}
}
