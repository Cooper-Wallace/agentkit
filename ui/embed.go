package ui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFiles embed.FS

// DistFS returns the embedded Vite production bundle rooted at dist/.
func DistFS() (fs.FS, error) {
	return fs.Sub(distFiles, "dist")
}
