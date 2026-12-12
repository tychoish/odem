package ep

import (
	"cmp"
	"context"

	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/release"
)

type DeployFlags struct {
	Instance string `flag:"instance" help:"systemd service instance name / target host"`
	Global   bool   `flag:"global" help:"manage global systemd unit instead of user unit"`
}

type BuildCmd struct {
	Odem    BuildOdemCmd   `cmd:"odem" help:"build local binary"`
	Link    BuildLinkCmd   `cmd:"link" help:"ensure a welformed symlink to a location in the sytsem path (as configured)"`
	All     BuildAllCmd    `cmd:"all" help:"build artifacts for odem release; must run inside of the odem git repository"`
	Update  BuildUpdateCmd `cmd:"update" help:"update the local repo/checkout"`
	Release ReleaseCmd     `cmd:"release" help:"release automation"`
	DeployC DeployCmd      `cmd:"deploy" help:"deploy, and manage odem services (local or remote); require bootstrapping"`
}

func (b *BuildCmd) CommandAliases() map[string]string {
	return map[string]string{
		"push": "deploy",
	}
}

func (b *BuildCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

type BuildOdemCmd struct{}

func (BuildOdemCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, false, DeployFlags{}, "", release.LocalBuild)
}

type BuildLinkCmd struct{}

func (BuildLinkCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, false, DeployFlags{}, "", release.EnsureLink)
}

type BuildAllCmd struct {
	DryRun bool `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
}

func (c *BuildAllCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, DeployFlags{}, "", release.BuildArtifacts)
}

type BuildUpdateCmd struct{}

func (BuildUpdateCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, false, DeployFlags{}, "", release.LocalUpdate)
}

type ReleaseCmd struct {
	Upload UploadCmd `cmd:"upload" help:"upload built artifacts for the given release tag to GitHub"`
}

func (r *ReleaseCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

type UploadCmd struct {
	DryRun bool   `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Tag    string `flag:"tag" short:"t" required:"true" help:"git tag / version string to upload (e.g. v1.2.3)"`
}

func (u *UploadCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, u.DryRun, DeployFlags{}, u.Tag, release.UploadArtifacts)
}

type DeployCmd struct {
	Build   DeployBuildCmd   `cmd:"build" help:"builds the release artifact; requires bootstrapping"`
	Update  DeployUpdateCmd  `cmd:"update" help:"updates the checkout; requires bootstrapping"`
	Service DeployServiceCmd `cmd:"service" help:"update, build, and restart the service"`
	Restart DeployRestartCmd `cmd:"restart" help:"restart the service"`
	DB      DeployDBCmd      `cmd:"db" help:"rebuild the database if new views have been built"`
}

func (d *DeployCmd) CommandAliases() map[string]string {
	return map[string]string{
		"rebuild":  "db",
		"database": "db",
	}
}

func (d *DeployCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

type DeployBuildCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables write operations"`
	Deploy DeployFlags `flag:"deploy"`
}

func (c *DeployBuildCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, c.Deploy, "", release.BuildForDeploy)
}

type DeployUpdateCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables write operations"`
	Deploy DeployFlags `flag:"deploy"`
}

func (c *DeployUpdateCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, c.Deploy, "", release.UpdateForDeploy)
}

type DeployServiceCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables write operations"`
	Deploy DeployFlags `flag:"deploy"`
}

func (c *DeployServiceCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, c.Deploy, "", release.Deploy)
}

type DeployRestartCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables write operations"`
	Deploy DeployFlags `flag:"deploy"`
}

func (c *DeployRestartCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, c.Deploy, "", release.RestartService)
}

type DeployDBCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables write operations"`
	Deploy DeployFlags `flag:"deploy"`
}

func (c *DeployDBCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, c.DryRun, c.Deploy, "", db.RebuildCommand)
}

func runBuildOp(
	ctx context.Context,
	dryRun bool,
	dep DeployFlags,
	tag string,
	fn func(context.Context, *odem.Configuration) error,
) error {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conf.Runtime.DryRun = dryRun
	conf.Build.Tag = tag
	conf.Build.Deploy.Remote = cmp.Or(dep.Instance, conf.Build.Deploy.Remote)
	conf.Build.Deploy.Intstance = dep.Instance
	conf.Build.Deploy.GlobalService = cmp.Or(dep.Global, conf.Build.Deploy.GlobalService)
	return fn(ctx, conf)
}
