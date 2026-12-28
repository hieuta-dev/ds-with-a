// Package web embeds the web pages. See specs/contracts/interfaces.md, section 4.
package web

import "embed"

//go:embed index.html not-found.html static
var Files embed.FS
