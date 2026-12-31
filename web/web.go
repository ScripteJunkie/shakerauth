// Package web holds the pages, fonts, icons and wallpapers built into the program.
package web

import (
	"embed"
	"io/fs"
)

// The scripts and styles are in src, and "go generate ./web" bundles them into static: app.js and app.css, and theme.js,
// which is separate because it has to run before the page is drawn.
//
//go:generate go tool esbuild app=src/main.ts theme=src/theme.ts --bundle --minify --format=esm --target=es2022 --external:/fonts/* --external:/moon.jpg --external:/planets/* --outdir=static --log-level=warning

//go:embed static
var files embed.FS

var Static, _ = fs.Sub(files, "static")
