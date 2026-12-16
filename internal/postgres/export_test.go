package postgres

// MigrationFiles exposes the embedded migrations to the external tests, so a
// test can stop at an earlier schema version.
var MigrationFiles = migrationFiles
