package applets

import (
	"embed"
	"io/fs"
)

//go:embed all:kde-plasma6
var kdePlasma6Files embed.FS

// KDEPlasma6FS returns a filesystem rooted at the embedded KDE Plasma 6 plasmoid package.
func KDEPlasma6FS() (fs.FS, error) {
	return fs.Sub(kdePlasma6Files, "kde-plasma6")
}
