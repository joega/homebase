package models

import "time"

type ShoppingStore struct {
	ID, HouseholdID, Version                    int64
	Name, NameKey, CreateKey, CreateFingerprint string
	ArchivedAt                                  *time.Time
	CreatedAt, UpdatedAt                        time.Time
}
type ShoppingItem struct {
	ID, HouseholdID, Version                                                         int64
	EntryKey, CreateFingerprint, Title, Quantity                                     string
	StoreID                                                                          *int64
	Done                                                                             bool
	CreatedByAccountID, CreatedByPersonID, CompletedByAccountID, CompletedByPersonID *int64
	CreatedByName, CompletedByName                                                   string
	OriginalCreatedAt, CompletedAt, DeletedAt                                        *time.Time
	CreatedAt, UpdatedAt                                                             time.Time
}
