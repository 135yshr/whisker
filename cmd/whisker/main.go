package main

import (
	"github.com/135yshr/whisker/internal/cli"
)

// Stamped by the release build.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	cli.Main(cli.BuildInfo{Version: version, Commit: commit, Date: date})
}
