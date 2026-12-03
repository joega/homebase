// Package shopping owns household lists, store scope and pickup attribution.
package shopping

import (
	"app/attribution"
	"app/models"
	"errors"
	"time"
)

var ErrConflict = errors.New("shopping item, store or household context changed")
var ErrActorChanged = attribution.ErrActorChanged
var ErrCapacity = errors.New("too many shopping items; choose a smaller store scope")

type Actor = attribution.Actor
type Input struct {
	Key, Title, Quantity               string
	StoreID, Version, HouseholdVersion int64
}
type StoreInput struct {
	Key, Name                 string
	Version, HouseholdVersion int64
}
type ItemVersion struct {
	ID, Version int64
	Key         string
}
type Item struct {
	Record    models.ShoppingItem
	StoreName string
}
type Group struct {
	Name            string
	StoreID         *int64
	Archived        bool
	Pending, Picked []Item
}
type Board struct {
	Scope, ScopeName, Timezone string
	HouseholdVersion           int64
	ReadAt                     time.Time
	Groups                     []Group
	Stores                     []models.ShoppingStore
	PendingCount, PickedCount  int
	Captured                   []ItemVersion
}
