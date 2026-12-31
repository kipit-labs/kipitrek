// Package web embeds the built frontend (web/dist).
package web

import (
	"io/fs"
)

// Dist returns the built frontend with dist/ stripped.
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
