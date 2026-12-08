package main

import (
	"os"

	"github.com/Doomsbay/BoldKit/internal/cli"
)

var version = "dev"

func main() {
	cli.Execute(os.Args[1:], version)
}
