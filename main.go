package main

import (
	"os"

	"github.com/EugenMayer/forgecli/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
