// Package migrations embeds the SQL schema files so every binary carries them.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
