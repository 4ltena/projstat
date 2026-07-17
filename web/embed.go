// Package web exposes the embedded dashboard assets.
package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html style.css app.js batch.js vendor
var files embed.FS

// Static is the filesystem served by the HTTP server.
var Static fs.FS = files
