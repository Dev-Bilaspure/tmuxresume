package main

import (
	"os"
	"runtime/debug"

	"github.com/Dev-Bilaspure/tmuxresume/internal/cli"
)

var version = "dev"

func main() {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	os.Exit(cli.Execute(version))
}
