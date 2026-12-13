package ep

import (
	"context"
	"flag"
	"io"
	"os"

	"github.com/tychoish/fun/erc"
	"github.com/tychoish/odem"
)

type DocsCmd struct {
	Readme   ReadmeCmd   `cmd:"readme" help:"display README.md"`
	Licenses LicensesCmd `cmd:"licenses" help:"display LICENSE"`
}

func (d *DocsCmd) CommandAliases() map[string]string {
	return map[string]string{
		"README":   "readme",
		"LICENSES": "licenses",
	}
}

func (d *DocsCmd) Run(context.Context) error {
	return flag.ErrHelp
}

type ReadmeCmd struct{}

func (ReadmeCmd) Run(context.Context) error { return printDoc("README.md") }

type LicensesCmd struct{}

func (LicensesCmd) Run(context.Context) error { return printDoc("LICENSE") }

func printDoc(path string) (err error) {
	var ec erc.Collector
	defer func() { err = ec.Resolve() }()
	defer ec.Recover()

	f, err := odem.GetFile(path)
	if !ec.PushOk(err) {
		return
	}
	defer func() { ec.Push(f.Close()) }()

	_, err = io.Copy(os.Stderr, f)
	return err
}
