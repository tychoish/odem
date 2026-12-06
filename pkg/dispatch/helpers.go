package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"reflect"
	"strings"

	"github.com/tychoish/fun/erc"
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
		if newop := NewMinutesAppOperation(operation.String()); newop.Ok() {
			grip.Debug(grip.MPrintln("succeeded to identify %s on fallback", newop))
			return newop
		}

		if err != nil {
			grip.Warning(grip.MPrintf("operation %q is not valid, %v, retrying", operation.String(), err))
			return MinutesAppOpRetry
		}
	}

	grip.Debug(grip.MPrintln("selected", operation.String()))
	return operation
}

type aliasFilter func(string, MinutesOperation) (string, MinutesOperation)

func kebabTo(k string, sep string) string                                 { return strings.ReplaceAll(k, "-", sep) }
func joinKebabs(k string, v MinutesOperation) (string, MinutesOperation)  { return kebabTo(k, ""), v }
func kebab2Space(k string, v MinutesOperation) (string, MinutesOperation) { return kebabTo(k, " "), v }
func kebab2Dots(k string, v MinutesOperation) (string, MinutesOperation)  { return kebabTo(k, "."), v }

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

// ToParams merges rf with optional positional args and parent flags into reportui.Params.
func (rf ReportFlags) ToParams(args []string, parent *ReportFlags, defaultStdout bool) reportui.Params {
	var pName, pPrefix string
	var pLimit int
	var pYears []int
	var pStdout, pNoAsk bool
	if parent != nil {
		pName = parent.Name
		pLimit = parent.Limit
		pYears = parent.Years
		pStdout = parent.Stdout
		pPrefix = parent.Prefix
		pNoAsk = parent.NoAsk
	}
	firstArg := ""
	if len(args) > 0 {
		firstArg = args[0]
	}
	years := rf.Years
	if len(years) == 0 {
		years = pYears
	}
	return reportui.Params{
		Params: models.Params{
			Name:  cmp.Or(rf.Name, firstArg, pName),
			Limit: cmp.Or(rf.Limit, pLimit),
			Years: years,
		},
		ToStdout:              rf.Stdout || pStdout || defaultStdout,
		PathPrefix:            cmp.Or(rf.Prefix, pPrefix),
		SuppressInteractivity: rf.NoAsk || pNoAsk,
	}
}

// ReportOpCmd implements confl.Commander for a registered MinutesOperation.
type ReportOpCmd struct {
	odemcli.ConfigFlags
	ReportFlags
	Args []string `narg:"rest"`

	op         MinutesOperation
	parentCfgs []*odemcli.ConfigFlags
	parentRpt  *ReportFlags
}

func (c *ReportOpCmd) Run(ctx context.Context) error {
	cfgs := make([]odemcli.ConfigFlags, 0, 1+len(c.parentCfgs))
	cfgs = append(cfgs, c.ConfigFlags)
	for _, p := range c.parentCfgs {
		if p != nil {
			cfgs = append(cfgs, *p)
		}
	}
	return odemcli.RunWithDB(ctx, cfgs, nil, func(ctx context.Context, conn *db.Connection) error {
		return c.op.ReportDispatcher().Report(ctx, conn, c.ReportFlags.ToParams(c.Args, c.parentRpt, false))
	})
}

// BindReportOps populates op and parent flag pointers on every ReportOpCmd field
// of parent using the field's cmd: tag.
func BindReportOps(parent any, parentRpt *ReportFlags, parentCfgs ...*odemcli.ConfigFlags) {
	v := reflect.ValueOf(parent)
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	reportOpType := reflect.TypeFor[ReportOpCmd]()
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Type != reportOpType {
			continue
		}
		name := f.Tag.Get("cmd")
		op := NewMinutesAppOperation(name)
		erc.InvariantOk(op.Ok() && op.Registry().HasReporter(), fmt.Sprintf("invalid report operation %q", name))
		ptr := v.Field(i).Addr().Interface().(*ReportOpCmd)
		ptr.op = op
		ptr.parentCfgs = parentCfgs
		ptr.parentRpt = parentRpt
	}
}
