package release

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/masterminds/semver"
	"github.com/tychoish/fun/adt"
	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/ers"
	"github.com/tychoish/fun/exc"
	"github.com/tychoish/fun/irt"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/grip"
	"github.com/tychoish/grip/level"
	"github.com/tychoish/grip/send"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/logger"
)

const Name = "odem"

var (
	version   string
	buildTime string
	Version   adt.Once[*semver.Version]
	BuildTime adt.Once[time.Time]
)

func init() {
	Version.Set(func() *semver.Version { return erc.Must(semver.NewVersion(cmp.Or(version, GitDescribe()))) })
	BuildTime.Set(func() time.Time {
		return erc.Must(time.Parse(time.RFC3339, cmp.Or(buildTime, "1986-05-19T00:00:00+00:00")))
	})
}

func IsPrerelease(version string) bool {
	return erc.Must(semver.NewVersion(version)).Prerelease() != ""
}

func GitDescribe() string {
	b := new(bytes.Buffer)

	err := new(exc.Command).WithName("git").WithArgs("describe").WithStdOutput(b).Run(context.TODO())
	grip.Debug(ers.Wrap(err, "git describe for release versioning"))

	return cmp.Or(string(bytes.TrimSpace(b.Bytes())), "v0.0.0-pre")
}

// UploadArtifacts uploads all .zip, .tar.gz, and .sha256 files found in the
// build directory for the given tag to the matching GitHub release using
// `gh release upload`.
func UploadArtifacts(ctx context.Context, conf *odem.Configuration) error {
	if conf.Build.Tag == "" {
		return fmt.Errorf("build tag is required for upload")
	}
	if err := ValidateVersion(conf.Build.Tag); err != nil {
		return err
	}

	var releaseID string
	if strings.HasPrefix(conf.Build.Tag, strut.JOIN.WithDash().Strings(Name, "")) {
		releaseID = conf.Build.Tag[len(Name)+1:]
	} else {
		releaseID = conf.Build.Tag
	}

	buildDir := filepath.Join(conf.Build.Path, strut.JOIN.WithDash().Strings(Name, conf.Build.Tag))
	if !fileExists(buildDir) {
		return fmt.Errorf("build directory %q does not exist", buildDir)
	}

	archives := &dt.Set[string]{}
	binaries := &dt.Set[string]{}
	checksums := &dt.Set[string]{}
	if err := filepath.WalkDir(buildDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		name := d.Name()
		switch {
		case strings.Contains(name, "386"):
			break
		case strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz"):
			archives.Add(strut.JOIN.WithConcat().Strings(path, "#archive: ", name))
		case strings.HasSuffix(name, ".sha256"):
			checksums.Add(strut.JOIN.WithConcat().Strings(path, "#checksum (sha256): ", name))
		}

		return nil
	}); err != nil {
		return err
	}
	if zw := filepath.Join(buildDir, "windows-amd64.lzma", strut.JOIN.WithDot().Strings(Name, "exe")); fileExists(zw) {
		binaries.Add(strut.JOIN.WithConcat().Strings(zw, "#binary (+upx+lzma): ", zw))
	}
	if zw := filepath.Join(buildDir, "linux-amd64.lzma", Name); fileExists(zw) {
		binaries.Add(strut.JOIN.WithConcat().Strings(zw, "#binary (+upx+lzma): ", zw))
	}
	if zw := filepath.Join(buildDir, strut.JOIN.WithConcat().Strings(Name, "32")); fileExists(zw) {
		binaries.Add(strut.JOIN.WithConcat().Strings(zw, "#binary (+upx+lzma) linux-32bit: ", zw))
	}
	if zw := filepath.Join(buildDir, strut.JOIN.WithDot().Strings(Name, ".app")); fileExists(zw) {
		binaries.Add(strut.JOIN.WithConcat().Strings(zw, "#binary (+upx+lzma) macOS : ", zw))
	}

	if archives.Len()+binaries.Len()+checksums.Len() == 0 {
		grip.Warning(grip.MPrintf("no artifacts found in %q", buildDir))
		return nil
	}

	grip.Info(grip.KV("op", "upload artifacts").
		KV("release", releaseID).
		KV("tag", conf.Build.Tag).
		KV("num", archives.Len()+binaries.Len()+checksums.Len()))

	w := send.MakeWriterSender(logger.Plain(ctx).Sender())
	w.Store(level.Info)
	return erc.Join(
		new(exc.Command).WithName("gh").WithArgs(irt.Collect(irt.Chain(irt.Args(irt.Args("release", "upload", releaseID, "--clobber"), binaries.Iterator())))...).WithStdOutput(w).WithStdError(w).Run(ctx),
		new(exc.Command).WithName("gh").WithArgs(irt.Collect(irt.Chain(irt.Args(irt.Args("release", "upload", releaseID, "--clobber"), archives.Iterator())))...).WithStdOutput(w).WithStdError(w).Run(ctx),
		new(exc.Command).WithName("gh").WithArgs(irt.Collect(irt.Chain(irt.Args(irt.Args("release", "upload", releaseID, "--clobber"), checksums.Iterator())))...).WithStdOutput(w).WithStdError(w).Run(ctx),
	)
}
