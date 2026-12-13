package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"strings"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/grip"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/infra"
	"github.com/tychoish/odem/pkg/models"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/reportui"
)

func isOk[T interface{ Ok() bool }](in T) bool { return in.Ok() }
func toOp(in int) MinutesOperation             { return MinutesOperation(in) }
func toString[T fmt.Stringer](in T) string     { return in.String() }

func resolver[T any, I ~func(context.Context, *db.Connection, T) error](reg MinutesOpRegistration, op I) I {
	return func(ctx context.Context, conn *db.Connection, arg T) error {
		if op == nil {
			return cmp.Or(reg.err, reg.unavailable())
		}
		return op(ctx, conn, arg)
	}
}

func fuzzySelectOperation(arg string) MinutesOperation {
	arg = strings.ReplaceAll(arg, " ", "-")
	grip.Debug(grip.MPrintln("selecting operation to dispatch", arg))

	operation := NewMinutesAppOperation(arg)

	if !operation.Ok() {
		var err error
		operation, err = infra.NewFuzzySearch[MinutesOperation](AllMinutesAppOps()).Prompt("odem operation").FindOne()
		if operation.Ok() {
			return operation
		}

		if err != nil {
			grip.Warning(grip.MPrintf("operation %q is not valid, %v, retrying", operation.String(), err))
			return MinutesAppOpRetry
		}
	}

	grip.Debug(grip.MPrintln("selected", operation.String()))
	return operation
}

// AllMinutesAppNavigatorOps returns operations suitable for the navigator UI:
// all reporter ops excluding Retry and Exit, which are handled by the
// navigator's own menu structure.
func AllMinutesAppNavigatorOps() iter.Seq[MinutesOperation] {
	return func(yield func(MinutesOperation) bool) {
		for op := range AllMinutesAppOps() {
			switch {
			case op == MinutesAppOpRetry:
				continue
			case op == MinutesAppOpExit:
				continue
			case !op.Registry().HasReporter():
				continue
			case !yield(op):
				return
			}
		}
	}
}

// ReportFlags holds CLI flags common to report and fuzzy commands.
type ReportFlags struct {
	Name   string `flag:"name" help:"query target name (leader, song, singing, word, or locality)"`
	Limit  int    `flag:"limit" help:"maximum number of results to return"`
	Years  []int  `flag:"year" sep:"," help:"filter by year(s) (repeatable or comma-separated; negative excludes)"`
	Stdout bool   `flag:"stdout" short:"o" help:"write report to stdout instead of a file"`
	Prefix string `flag:"prefix" help:"output directory prefix for report files"`
	NoAsk  bool   `flag:"no-ask" help:"suppress interactive fuzzy selection prompts"`
}

// ToParams converts rf and optional positional args into reportui.Params.
func (rf ReportFlags) ToParams(args []string) reportui.Params {
	firstArg := ""
	if len(args) > 0 {
		firstArg = args[0]
	}
	return reportui.Params{
		Params: models.Params{
			Name:  cmp.Or(rf.Name, firstArg),
			Limit: rf.Limit,
			Years: rf.Years,
		},
		ToStdout:              rf.Stdout,
		PathPrefix:            rf.Prefix,
		SuppressInteractivity: rf.NoAsk,
	}
}

// ReportOpCmd implements confl.Commander for a registered MinutesOperation.
type ReportOpCmd struct {
	ReportFlags
	Args []string `narg:"rest"`

	op MinutesOperation
}

func (c *ReportOpCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conn, err := db.Connect(ctx)
	if err != nil {
		return err
	}
	return c.op.ReportDispatcher().Report(ctx, conn, c.ToParams(c.Args))
}

// ReportSubcommands returns dynamic confl subcommand specs for every
// registered reporter operation, preserving unique non-self CLI aliases.
func ReportSubcommands() []confl.SubcommandSpec {
	var specs []confl.SubcommandSpec
	for op := range AllMinutesAppOps() {
		reg := op.Registry()
		if !reg.HasReporter() {
			continue
		}
		seen := map[string]struct{}{reg.Command: {}}
		var aliases []string
		for _, a := range reg.Aliases {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			if _, dup := seen[a]; dup {
				continue
			}
			seen[a] = struct{}{}
			aliases = append(aliases, a)
		}
		opCopy := op
		specs = append(specs, confl.SubcommandSpec{
			Name:    reg.Command,
			Help:    reg.Description,
			Aliases: aliases,
			Cmd:     &ReportOpCmd{op: opCopy},
		})
	}
	return specs
}
