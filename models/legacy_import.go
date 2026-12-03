package models

import "time"

type LegacyImportLock struct{ ID int64 }
type LegacyImport struct {
	ID, HouseholdID                                                                      int64
	Namespace, SnapshotSHA256, SchemaSHA256, PlanSHA256, SourceTimezone, Variant, Counts string
	CreatedAt                                                                            time.Time
}
type LegacyImportRecord struct {
	ID, LegacyImportID, SourceID, TargetID                    int64
	Entity, SourceKey, TargetTable, TargetKey, Cycle, Payload string
}
type LegacyImportSetting struct {
	ID, LegacyImportID int64
	Key                string
	Value              []byte
	Blob               bool
}
type LegacyImportPreference struct {
	ID, LegacyImportID, PersonID int64
	CalendarMode                 string
}
type PersonPhoto struct {
	PersonID   int64
	Content    []byte
	SHA256     string
	ImportedAt time.Time
}
