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
	Target   string `flag:"target" help:"deploy target"`
	Global   bool   `flag:"global" help:"manage global systemd unit instead of user unit"`
}

type BuildCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Deploy DeployFlags `flag:"deploy"`

	Odem    buildLeafCmd `cmd:"odem" help:"build local binary"`
	Link    buildLeafCmd `cmd:"link" help:"ensure a welformed symlink to a location in the sytsem path (as configured)"`
	All     buildLeafCmd `cmd:"all" help:"build artifacts for odem release; must run inside of the odem git repository"`
	Update  buildLeafCmd `cmd:"update" help:"update the local repo/checkout"`
	Release ReleaseCmd   `cmd:"release" help:"release automation"`
	DeployC DeployCmd    `cmd:"deploy" help:"deploy, and manage odem services (local or remote); require bootstrapping"`
}

func (b *BuildCmd) CommandAliases() map[string]string {
	return map[string]string{
		"push": "deploy",
	}
}

func (b *BuildCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

func (b *BuildCmd) bind() {
	buildDry := []*bool{&b.DryRun}
	buildDep := []*DeployFlags{&b.Deploy}

	bindLeaf := func(l *buildLeafCmd, fn func(context.Context, *odem.Configuration) error, extraDry []*bool, extraDep []*DeployFlags) {
		l.action = fn
		l.parentDry = extraDry
		l.parentDep = extraDep
	}

	bindLeaf(&b.Odem, release.LocalBuild, buildDry, buildDep)
	bindLeaf(&b.Link, release.EnsureLink, buildDry, buildDep)
	bindLeaf(&b.All, release.BuildArtifacts, buildDry, buildDep)
	bindLeaf(&b.Update, release.LocalUpdate, buildDry, buildDep)

	relDry := []*bool{&b.Release.DryRun, &b.DryRun}
	b.Release.Upload.parentDry = relDry

	depDry := []*bool{&b.DeployC.DryRun, &b.DryRun}
	depFlags := []*DeployFlags{&b.DeployC.Deploy, &b.Deploy}
	bindLeaf(&b.DeployC.Build, release.BuildForDeploy, depDry, depFlags)
	bindLeaf(&b.DeployC.Update, release.BuildForDeploy, depDry, depFlags)
	bindLeaf(&b.DeployC.Service, release.Deploy, depDry, depFlags)
	bindLeaf(&b.DeployC.Restart, release.RestartService, depDry, depFlags)
	bindLeaf(&b.DeployC.DB, db.RebuildCommand, depDry, depFlags)
}

type ReleaseCmd struct {
	DryRun bool      `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Upload UploadCmd `cmd:"upload" help:"upload built artifacts for the given release tag to GitHub"`
}

func (r *ReleaseCmd) Run(_ context.Context) error {
	return odemcli.ErrShowHelp
}

type UploadCmd struct {
	DryRun bool   `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Tag    string `flag:"tag" short:"t" required:"true" help:"git tag / version string to upload (e.g. v1.2.3)"`

	parentDry []*bool
}

func (u *UploadCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, u.DryRun, DeployFlags{}, u.Tag, u.parentDry, nil, release.UploadArtifacts)
}

type DeployCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Deploy DeployFlags `flag:"deploy"`

	Build   buildLeafCmd `cmd:"build" help:"builds the release artifact; requires bootstrapping"`
	Update  buildLeafCmd `cmd:"update" help:"updates the checkout; requires bootstrapping"`
	Service buildLeafCmd `cmd:"service" help:"update, build, and restart the service"`
	Restart buildLeafCmd `cmd:"restart" help:"restart the service"`
	DB      buildLeafCmd `cmd:"db" help:"rebuild the database if new views have been built"`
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

type buildLeafCmd struct {
	DryRun bool        `flag:"dry-run" short:"n" help:"disables all (most?) write operations for some (admin) operations"`
	Deploy DeployFlags `flag:"deploy"`

	action    func(context.Context, *odem.Configuration) error
	parentDry []*bool
	parentDep []*DeployFlags
}

func (l *buildLeafCmd) Run(ctx context.Context) error {
	return runBuildOp(ctx, l.DryRun, l.Deploy, "", l.parentDry, l.parentDep, l.action)
}

func runBuildOp(
	ctx context.Context,
	ownDry bool,
	ownDep DeployFlags,
	tag string,
	parentDry []*bool,
	parentDep []*DeployFlags,
	fn func(context.Context, *odem.Configuration) error,
) error {
	dryRun := ownDry
	for _, p := range parentDry {
		if p != nil && *p {
			dryRun = true
		}
	}

	dep := ownDep
	for _, p := range parentDep {
		if p == nil {
			continue
		}
		dep.Instance = cmp.Or(dep.Instance, p.Instance)
		dep.Target = cmp.Or(dep.Target, p.Target)
		dep.Global = dep.Global || p.Global
	}

	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return err
	}
	conf.Runtime.DryRun = dryRun
	conf.Build.Tag = tag
	conf.Build.Deploy.Remote = cmp.Or(dep.Instance, conf.Build.Deploy.Remote)
	conf.Build.Deploy.Target = dep.Target
	conf.Build.Deploy.Intstance = dep.Instance
	conf.Build.Deploy.GlobalService = cmp.Or(dep.Global, conf.Build.Deploy.GlobalService)
	return fn(ctx, conf)
}
