// Package ep (entrypoint) holds the implementation of the CLI
// handling/dispatching glue for all the commands.
package ep

import (
	"context"

	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/release"
)

// RootCmd is the top-level CLI struct parsed by tychoish/fun/confl.
type RootCmd struct {
	odemcli.ConfigFlags

	Setup     SetupCmd    `cmd:"setup" help:"initialize the cached/local database"`
	Navigator NavigateCmd `cmd:"navigator" help:"interactive state-machine navigator: drill into leaders, songs, or singings via chained fzf menus"`
	Fuzzy     FuzzyCmd    `cmd:"fuzzy" help:"a report-like interface that writes the results of queries to the console."`
	Report    ReportCmd   `cmd:"report" help:"generate a markdown report for a singer"`
	MCP       MCPCmd      `cmd:"mcp" help:"run an MCP server (stdio) that provides access to Sacred Harp Minutes Data and analysis."`
	Telegram  TelegramCmd `cmd:"telegram" help:"telegram chat bot service"`
	Version   VersionCmd  `cmd:"version" help:"returns the version and build information of the binary"`
	Docs      DocsCmd     `cmd:"docs" help:"access to 'odem' package documentation"`
	Hacking   HackingCmd  `cmd:"hacking" help:"hacking and testing"`
	Build     BuildCmd    `cmd:"build" help:"project automation and release tools"`
}

func (r *RootCmd) CommandAliases() map[string]string {
	return map[string]string{
		"v":        "version",
		"hack":     "hacking",
		"tg":       "telegram",
		"nav":      "navigator",
		"navigate": "navigator",
		"menu":     "navigator",
		"drill":    "navigator",
		"fzf":      "fuzzy",
		"rpt":      "report",
		"make":     "build",
	}
}

func (r *RootCmd) Run(ctx context.Context) error {
	odemcli.PrintUsage(odemcli.UsageWriter(ctx), release.Name, r)
	return nil
}

// NewRoot constructs a fully wired RootCmd ready for confl.ParseCommand / odemcli.Main.
func NewRoot() *RootCmd {
	r := &RootCmd{}
	rootCfg := &r.ConfigFlags

	r.Setup.parentCfg = rootCfg
	r.Setup.Reset.parentCfgs = []*odemcli.ConfigFlags{&r.Setup.ConfigFlags, rootCfg}

	r.Navigator.parentCfg = rootCfg
	r.MCP.parentCfg = rootCfg
	r.Telegram.parentCfg = rootCfg
	r.Hacking.parentCfg = rootCfg
	r.Version.parentCfg = rootCfg

	r.Docs.Readme.path = "README.md"
	r.Docs.Readme.parentCfgs = []*odemcli.ConfigFlags{&r.Docs.ConfigFlags, rootCfg}
	r.Docs.Licenses.path = "LICENSE"
	r.Docs.Licenses.parentCfgs = []*odemcli.ConfigFlags{&r.Docs.ConfigFlags, rootCfg}

	r.Fuzzy.parentCfg = rootCfg
	dispatch.BindReportOps(&r.Fuzzy, &r.Fuzzy.ReportFlags, &r.Fuzzy.ConfigFlags, rootCfg)

	r.Report.parentCfg = rootCfg
	r.Report.Generate.parentCfgs = []*odemcli.ConfigFlags{&r.Report.ConfigFlags, rootCfg}
	r.Report.Generate.parentRpt = &r.Report.ReportFlags
	r.Report.Batch.parentCfgs = []*odemcli.ConfigFlags{&r.Report.ConfigFlags, rootCfg}
	dispatch.BindReportOps(&r.Report, &r.Report.ReportFlags, &r.Report.ConfigFlags, rootCfg)

	r.Build.bind(rootCfg)

	return r
}
