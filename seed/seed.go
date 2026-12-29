// Package seed embeds the plants loaded into a new database.
package seed

import _ "embed"

//go:embed plants.json
var Plants []byte
