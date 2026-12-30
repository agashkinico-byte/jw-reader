package jwreader

import "embed"

// EmbeddedUI embeds the entire ./ui directory directly into the Go binary
// with zero file duplication on disk.
//
//go:embed ui
var EmbeddedUI embed.FS
