// Package migrations embeds the schema migrations, one directory per
// dialect, run with goose.
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed sqlite/*.sql
var files embed.FS

// SQLite is the migrations of the sqlite dialect.
func SQLite() fs.FS {
	sub, err := fs.Sub(files, "sqlite")
	if err != nil {
		panic(err) // the embedded directory is fixed at build time
	}
	return sub
}
