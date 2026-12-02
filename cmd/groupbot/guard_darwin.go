package main

import (
	native "groupbot/internal/execution/pi"
	"os"
)

func init() {
	if len(os.Args) > 1 && os.Args[1] == native.GuardCommand {
		if native.RunGuard(os.Args[2:]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}
