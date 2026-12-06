package release

import (
	"os"
	"strings"

	"github.com/masterminds/semver"
	"github.com/tychoish/fun/ers"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/grip"
)

func ValidateVersion(tag string) error {
	if strings.HasPrefix(tag, strut.JOIN.WithDash().Strings(Name, "")) {
		tag = tag[len(Name)+1:]
	}

	return ers.Wrapf(ignorevalue(semver.NewVersion(tag)), "could not parse version from %q", tag)
}

func ignorevalue[T any](_ T, err error) error { return err }

func mkdirdashp(path string) error {
	if fileExists(path) {
		return nil
	}
	grip.Info(grip.MPrintf("making directory %q", path))
	return os.MkdirAll(path, 0o766)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}
