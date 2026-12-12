package main

import (
	"github.com/tychoish/odem/cmd/ep"
	"github.com/tychoish/odem/pkg/odemcli"
)

func main() {
	odemcli.Main(&ep.RootCmd{})
}
