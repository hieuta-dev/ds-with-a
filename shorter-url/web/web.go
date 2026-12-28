// Package web holds the pages served to browsers.
package web

import "embed"

// Files holds index.html (GET /), not-found.html (the 404 body of GET /r) and
// static/* (GET /static/*).
//
//go:embed index.html not-found.html static
var Files embed.FS
