// Package theme embeds PapyrWM's built-in decoration themes.
//
// Each <name>.json file selects a renderer via "style" (papyr, win31,
// windowmaker or fasttracker), an optional titlebar height and every colour
// role. Users can override a built-in theme or add new ones in
// ~/.config/papyrwm/theme/.
package theme

import "embed"

// Files holds the built-in theme JSON files.
//
//go:embed *.json
var Files embed.FS
