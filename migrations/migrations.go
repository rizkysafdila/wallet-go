// Package migrations embeds SQL migrations so the binary and tests can
// self-migrate via golang-migrate's iofs source.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
