// Package legacysnapshot inspects standalone Home HQ SQLite snapshots without
// running application startup, migrations, backups, or target writes.
package legacysnapshot

import "errors"

var (
	ErrPath      = errors.New("snapshot must be an existing regular file without symlink path components")
	ErrTimezone  = errors.New("an explicit valid IANA source timezone is required")
	ErrSidecar   = errors.New("snapshot has a nonempty or unsafe WAL or rollback-journal sidecar")
	ErrChanged   = errors.New("snapshot identity or content changed during inspection")
	ErrIntegrity = errors.New("snapshot SQLite integrity check failed")
	ErrSchema    = errors.New("snapshot schema or migration markers are unsupported")
	ErrRead      = errors.New("snapshot could not be read safely")
)

const (
	VariantCurrent = "current-v1"
	VariantPeople  = "people-v1"
	VariantBase    = "base-v0"
)

type Report struct {
	SnapshotSHA256  string
	SchemaSHA256    string
	Size            int64
	SourceTimezone  string
	Variant         string
	Tables          map[string]Table
	RetainedCredits int64
}

// Table includes absent known tables, so absence never masquerades as a count
// of zero. Deferred data is inventoried, not migrated or activated.
type Table struct {
	Present    bool
	Rows       int64
	BlobValues int64
	BlobBytes  int64
	BlobSHA256 string
	Blobs      []Blob
}

// Blob is aggregate evidence for actual SQLite BLOB storage values in a column,
// including BLOB values stored in a declared TEXT settings column. SHA256 hashes
// rowid/length/bytes frames ordered by rowid; no row values or keys are returned.
type Blob struct {
	Column string
	Values int64
	Bytes  int64
	SHA256 string
}
