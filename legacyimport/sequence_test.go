package legacyimport

import (
	"app/legacysnapshot"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestPreflightRejectsExhaustedSequenceBackedSourceIDs(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*legacysnapshot.Data)
	}{
		{"person", func(d *legacysnapshot.Data) { d.People[0].ID = math.MaxInt64 }},
		{"store", func(d *legacysnapshot.Data) { d.Stores[0].ID = math.MaxInt64 }},
		{"entry", func(d *legacysnapshot.Data) { d.Entries[0].ID = math.MaxInt64 }},
		{"credit", func(d *legacysnapshot.Data) { d.Credits[0].ID = math.MaxInt64 }},
		{"activity", func(d *legacysnapshot.Data) { d.Activities[0].SourceID = math.MaxInt64 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
			tc.edit(&d)
			_, e := Build(d, r, o)
			if !errors.Is(e, ErrValidation) || !strings.Contains(e.Error(), "column id") {
				t.Fatal("exhausted source identity was not blocked before target writes")
			}
		})
	}
}
