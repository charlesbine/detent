package detent

import "embed"

// Frontend contains the production dashboard built by Vite.
//
//go:embed all:dist/client
var Frontend embed.FS
