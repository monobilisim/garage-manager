package main

import (
	"os"

	"github.com/monobilisim/garage-manager/internal/cli"
)

var version = "dev"

func main() {
	os.Exit(cli.Execute(version))
}
