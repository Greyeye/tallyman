package main

import (
	"os"

	"github.com/greyeye/tallyman/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
