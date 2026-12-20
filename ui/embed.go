// Package ui provides the embedded HTML and static assets.
package ui

import "embed"

// Files contains the application templates and static assets.
//
//go:embed html static
var Files embed.FS
