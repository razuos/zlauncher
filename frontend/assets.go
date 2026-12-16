package frontend

import "embed"

// Dist holds the built frontend assets for embedding into the Wails binary.
//
//go:embed all:dist
var Dist embed.FS
