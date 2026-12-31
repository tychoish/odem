package odemcli

import (
	"cmp"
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

type configFlagProvider interface {
	configFlags() *ConfigFlags
}

// ConfigFlags defines the configuration file and logging threshold flags shared
// across commands. Fields omit default: tags so values specified at either a
// parent or child command level can be merged via ResolveConfig.
type ConfigFlags struct {
	Conf  string         `flag:"conf" help:"Set the path to override the default config file path (default: ~/.odem.yaml)"`
	Level level.Priority `flag:"level" enum:"emergency=250,alert=225,critical=200,error=175,warning=150,notice=125,info=100,debug=50,trace=25" help:"specify logging threshold (default: info)"`
}

func (c *ConfigFlags) configFlags() *ConfigFlags { return c }

// ResolveConfig reads the configuration file and applies flag overrides and
// runtime defaults. Flag slices should be ordered from most specific (leaf
// command) to least specific (parent/root).
func ResolveConfig(flags ...ConfigFlags) (*odem.Configuration, error) {
	var confPath string
	var lvl level.Priority
	for _, f := range flags {
		if confPath == "" {
			confPath = f.Conf
		}
		if lvl == level.Invalid {
			lvl = f.Level
		}
	}

	confPath = cmp.Or(confPath, "~/.odem.yaml")
	conf, err := odem.ReadConfiguration(home.TryExpandDirectory(confPath))
	if err != nil {
		return nil, err
	}

	conf.Settings.Level = cmp.Or(lvl, conf.Settings.Level, level.Info)
	grip.Sender().SetPriority(conf.Settings.Level)
	grip.Debug("loaded configuration")

	conf.Runtime.Hostname, _ = os.Hostname()
	conf.Reports.BasePath = cmp.Or(conf.Reports.BasePath, filepath.Join(erc.Must(os.Getwd()), "build"))
	conf.Services.Port = cmp.Or(conf.Services.Port, 1844)
	conf.Services.Address = cmp.Or(conf.Services.Address, "127.0.0.1")

	conf.Build.Path = cmp.Or(conf.Build.Path, "build")
	conf.Build.BinaryLink = cmp.Or(conf.Build.BinaryLink, filepath.Join("/usr/local/bin", release.Name))

	if conf.Secretary.DBPath == "" {
		conf.Secretary.DBPath = defaultSecretaryDBPath()
	}
	conf.Secretary.DBPath = home.TryExpandDirectory(conf.Secretary.DBPath)
	if conf.Secretary.GoogleCredentialsFile != "" {
		conf.Secretary.GoogleCredentialsFile = home.TryExpandDirectory(conf.Secretary.GoogleCredentialsFile)
	}
	conf.Secretary.DefaultBook = cmp.Or(conf.Secretary.DefaultBook, "Denson 2025")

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

func defaultSecretaryDBPath() string {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "odem", "secretary.db")
	}
	return "~/.local/share/odem/secretary.db"
}
