package ep

import (
	"context"
	"io"

	"github.com/tychoish/fun/erc"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/odemcli"
)

type DocsCmd struct {
	odemcli.ConfigFlags
	Readme   docLeafCmd `cmd:"readme" help:"display README.md"`
	Licenses docLeafCmd `cmd:"licenses" help:"display LICENSE"`
}

func (d *DocsCmd) CommandAliases() map[string]string {
	return map[string]string{
		"README":   "readme",
		"LICENSES": "licenses",
	}
}

func (d *DocsCmd) Run(ctx context.Context) error {
	odemcli.PrintUsage(odemcli.UsageWriter(ctx), "odem docs", d)
	return nil
}

type docLeafCmd struct {
	odemcli.ConfigFlags
	path       string
	parentCfgs []*odemcli.ConfigFlags
}

func (d *docLeafCmd) Run(ctx context.Context) (err error) {
	var ec erc.Collector
	defer func() { err = ec.Resolve() }()
	defer ec.Recover()

	f, err := odem.GetFile(d.path)
	if !ec.PushOk(err) {
		return
	}
	defer func() { ec.Push(f.Close()) }()

	_, err = io.Copy(odemcli.UsageWriter(ctx), f)
	return err
}
