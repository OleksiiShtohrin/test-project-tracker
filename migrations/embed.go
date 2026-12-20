package migrations

import _ "embed"

// InitialSchema contains the SQL statement that creates the users table.
//
//go:embed 001_create_users.sql
var InitialSchema string
