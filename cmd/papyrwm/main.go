package main

import "papyrwm/internal/wm"

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

func main() {
	wm.Run(Version, Commit, BuildTime)
}
