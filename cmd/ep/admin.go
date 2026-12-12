package ep

import (
	"context"

	"github.com/tychoish/grip"
	"github.com/tychoish/grip/message"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/infra"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/release"
)

type VersionCmd struct{}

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
	Reset SetupResetCmd `cmd:"reset" help:"remove the cached/local database"`
}

func (s *SetupCmd) Run(ctx context.Context) error {
	ctx, _, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	return db.Init(ctx)
}

type SetupResetCmd struct{}

func (s *SetupResetCmd) Run(_ context.Context) error {
	return db.Reset()
}

type HackingCmd struct{}

func (h *HackingCmd) Run(ctx context.Context) error {
	_, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	grip.Info(grip.MPrintln("🤖 🎶", release.Version.Resolve()))
	for k, v := range infra.IterStruct(conf) {
		grip.Info(grip.MPrintf("%s -> %+v", k, v))
	}
	return nil
}
