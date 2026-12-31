// Package mockcolors is the single name→colour table shared by the
// papyr-mock test client and the integration tests that verify its pixels.
package mockcolors

import "strings"

// Fallback is the RRGGBB colour papyr-mock paints for unknown names.
const Fallback = "888888"

// Sequence is the deterministic colour cycle used when spawning test windows.
var Sequence = []string{
	"red", "green", "blue", "yellow", "cyan",
	"magenta", "orange", "indigo", "violet", "white",
}

var colors = map[string]string{
	"red":     "ff0000",
	"green":   "00ff00",
	"blue":    "0000ff",
	"yellow":  "ffff00",
	"magenta": "ff00ff",
	"cyan":    "00ffff",
	"orange":  "ffa500",
	"white":   "ffffff",
	"indigo":  "4b0082",
	"violet":  "ee82ee",
}

// Lookup returns the RRGGBB hex colour for a mock name (case-insensitive).
func Lookup(name string) (string, bool) {
	c, ok := colors[strings.ToLower(name)]
	return c, ok
}
