package ep

import (
	"context"

	"github.com/tychoish/grip"
	"github.com/tychoish/grip/message"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/infra"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/release"
)

type VersionCmd struct {
	odemcli.ConfigFlags
	parentCfg *odemcli.ConfigFlags
}

func (v *VersionCmd) Run(_ context.Context) error {
	ver := release.Version.Resolve().String()
	grip.Log(grip.Sender().Priority(), message.Fields{
		"name":       release.Name,
		"version":    ver,
		"release":    ver,
		"build_time": release.BuildTime.Resolve(),
	})
	return nil
}

type SetupCmd struct {
	odemcli.ConfigFlags
	Reset SetupResetCmd `cmd:"reset" help:"remove the cached/local database"`

	parentCfg *odemcli.ConfigFlags
}

func (s *SetupCmd) Run(ctx context.Context) error {
	return odemcli.RunWithConfig(ctx, []odemcli.ConfigFlags{s.ConfigFlags, derefCfg(s.parentCfg)}, nil, func(ctx context.Context, _ *odem.Configuration) error {
		return db.Init(ctx)
	})
}

type SetupResetCmd struct {
	odemcli.ConfigFlags
	parentCfgs []*odemcli.ConfigFlags
}

func (s *SetupResetCmd) Run(_ context.Context) error {
	return db.Reset()
}

type HackingCmd struct {
	odemcli.ConfigFlags
	parentCfg *odemcli.ConfigFlags
}

func (h *HackingCmd) Run(ctx context.Context) error {
	return odemcli.RunWithConfig(ctx, []odemcli.ConfigFlags{h.ConfigFlags, derefCfg(h.parentCfg)}, nil, func(_ context.Context, conf *odem.Configuration) error {
		grip.Info(grip.MPrintln("🤖 🎶", release.Version.Resolve()))
		for k, v := range infra.IterStruct(conf) {
			grip.Info(grip.MPrintf("%s -> %+v", k, v))
		}
		return nil
	})
}

func derefCfg(p *odemcli.ConfigFlags) odemcli.ConfigFlags {
	if p == nil {
		return odemcli.ConfigFlags{}
	}
	return *p
}
