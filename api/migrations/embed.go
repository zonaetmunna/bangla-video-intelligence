// Package migrations holds the SQL migrations, embedded into the binary.
// File names follow golang-migrate: NNNNNN_name.up.sql / NNNNNN_name.down.sql.
package migrations

import "embed"

// FS contains every *.sql file in this folder.
//
//go:embed *.sql
var FS embed.FS
