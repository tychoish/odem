package odemcli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/tychoish/fun/erc"
	"github.com/tychoish/grip"
	"github.com/tychoish/grip/level"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/home"
	"github.com/tychoish/odem/pkg/release"
)

// ConfigFlags defines the configuration file and logging threshold flags shared
// across commands. Fields omit default: tags so values specified at either a
// parent or child command level can be merged via ResolveConfig.
type ConfigFlags struct {
	Conf  string `flag:"conf" help:"Set the path to override the default config file path (default: ~/.odem.yaml)"`
	Level string `flag:"level" help:"specify logging threshold: emergency|alert|critical|error|warning|notice|info|debug (default: info)"`
}

// ResolveConfig reads the configuration file and applies flag overrides and
// runtime defaults. Flag slices should be ordered from most specific (leaf
// command) to least specific (parent/root).
func ResolveConfig(flags ...ConfigFlags) (*odem.Configuration, error) {
	var confPath, lvlStr string
	for _, f := range flags {
		if confPath == "" {
			confPath = f.Conf
		}
		if lvlStr == "" {
			lvlStr = f.Level
		}
	}

	if lvlStr != "" && level.FromString(lvlStr) == level.Invalid {
		return nil, fmt.Errorf("%q is not a valid logging level", lvlStr)
	}

	confPath = cmp.Or(confPath, "~/.odem.yaml")
	conf, err := odem.ReadConfiguration(home.TryExpandDirectory(confPath))
	if err != nil {
		return nil, err
	}

	conf.Settings.Level = cmp.Or(level.FromString(lvlStr), conf.Settings.Level, level.Info)
	grip.Sender().SetPriority(conf.Settings.Level)
	grip.Debug("loaded configuration")

	conf.Runtime.Hostname, _ = os.Hostname()
	conf.Reports.BasePath = cmp.Or(conf.Reports.BasePath, filepath.Join(erc.Must(os.Getwd()), "build"))
	conf.Services.Port = cmp.Or(conf.Services.Port, 1844)
	conf.Services.Address = cmp.Or(conf.Services.Address, "127.0.0.1")

	conf.Build.Path = cmp.Or(conf.Build.Path, "build")
	conf.Build.BinaryLink = cmp.Or(conf.Build.BinaryLink, filepath.Join("/usr/local/bin", release.Name))

	if len(conf.Build.Targets) == 0 {
		conf.Build.Targets = append(conf.Build.Targets, struct {
			GOOS   string `bson:"GOOS" json:"GOOS" yaml:"GOOS"`
			GOARCH string `bson:"GOARCH" json:"GOARCH" yaml:"GOARCH"`
		}{
			GOOS:   runtime.GOOS,
			GOARCH: runtime.GOARCH,
		})
	}

	return conf, nil
}
