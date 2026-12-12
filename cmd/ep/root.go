// Package ep (entrypoint) holds the implementation of the CLI
// handling/dispatching glue for all the commands.
package ep

import (
	"context"

	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/odemcli"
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

func (r *RootCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

// NewRoot constructs a fully wired RootCmd ready for confl.ParseCommand / odemcli.Main.
func NewRoot() *RootCmd {
	r := &RootCmd{}

	r.Docs.Readme.path = "README.md"
	r.Docs.Licenses.path = "LICENSE"

	dispatch.BindReportOps(&r.Fuzzy, &r.Fuzzy.ReportFlags)

	r.Report.Generate.parentRpt = &r.Report.ReportFlags
	dispatch.BindReportOps(&r.Report, &r.Report.ReportFlags)

	r.Build.bind()

	return r
}
