package legacyimport

import (
	"app/legacysnapshot"
	"app/models"
	"app/recurrence"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fixtureKey(id int64) string { return fmt.Sprintf("%032x", id) }
func plannerFixture(variant string) (legacysnapshot.Data, legacysnapshot.Report, Options) {
	d := legacysnapshot.Data{Entries: []legacysnapshot.Entry{
		{ID: 10, Kind: "event", Title: "Synthetic monthly appointment", Owner: "Household", Routine: "Morning", Date: "2026-01-31", Start: "10:00", End: "11:00"},
		{ID: 20, Kind: "chore", Title: "Synthetic daily task", Owner: "Household", Routine: "Morning", Daily: 1, Done: 1},
		{ID: 30, Kind: "chore", Title: "Synthetic once task", Owner: "Anyone", Routine: "Evening", Done: 1},
		{ID: 40, Kind: "shopping", Title: "Synthetic groceries", Owner: "Anyone", Routine: "Morning", Done: 1, Quantity: "2 cartons and a spare"},
	}, Completions: []legacysnapshot.Completion{{EntryID: 20, Day: "2026-03-07"}, {EntryID: 20, Day: "2026-03-08"}}, Settings: []legacysnapshot.Setting{{Key: "initialized", Value: []byte("1")}}}
	if variant != legacysnapshot.VariantBase {
		d.People = []legacysnapshot.Person{{ID: 3, Name: "Excluded helper", Active: 1, ChoreEligible: 1, PhotoPresent: true, Photo: []byte("SYNTHETIC_PRIVATE_PHOTO")}, {ID: 1, Name: "Assignee current name", Active: 1, ChoreEligible: 1}, {ID: 2, Name: "Archived helper", Active: 0, ChoreEligible: 1, PhotoPresent: true, Photo: []byte{}}}
		for i := range d.Entries {
			d.Entries[i].EntryKey = fixtureKey(d.Entries[i].ID)
		}
		d.Entries[0].PersonID = idCopy(2)
		d.Entries[0].Owner = "Archived assignment snapshot"
		d.Entries[1].PersonID = idCopy(1)
		d.Entries[1].Owner = "Original assignee snapshot"
		d.Credits = []legacysnapshot.Credit{
			{ID: 101, EntryID: 20, EntryKey: fixtureKey(20), Cycle: "2026-03-07", Day: "2026-03-06", CompletedAt: "2026-03-08T06:30:00Z", PersonID: idCopy(2), PersonName: "Historical helper snapshot", Title: "Original task title"},
			{ID: 102, EntryID: 20, EntryKey: fixtureKey(999), Cycle: "once", Day: "2025-12-31", PersonName: "Unknown historical helper", Title: "Removed task with reused numeric ID"},
			{ID: 103, EntryID: 30, EntryKey: fixtureKey(30), Cycle: "once", Day: "2026-12-01", PersonID: idCopy(1), PersonName: "Ledger actor differs from entry", Title: "Original once title"},
		}
		d.Settings = append(d.Settings, legacysnapshot.Setting{Key: "people_v1", Value: []byte("1")})
	}
	if variant == legacysnapshot.VariantCurrent {
		d.People[0].ChoreEligible = 0
		for i := range d.Entries {
			d.Entries[i].RepeatEvery = 1
		}
		d.Entries[0].Repeat = "monthly"
		d.Entries[0].CreatedByID = idCopy(2)
		d.Entries[0].CreatedByName = "Creator original snapshot"
		d.Entries[0].CreatedAt = "2020-06-01T09:00:00+02:00"
		d.Entries[1].Repeat = "daily"
		d.Entries[1].CompletedByID = idCopy(1)
		d.Entries[1].CompletedByName = "Last entry actor must not fill every cycle"
		d.Entries[1].CompletedAt = "2026-03-08T12:00:00Z"
		d.Entries[2].CompletedByID = idCopy(0)
		d.Entries[2].CompletedByName = "Unknown one-time entry actor"
		d.Entries[3].ShopID = idCopy(9)
		d.Entries[3].CreatedByID = idCopy(2)
		d.Entries[3].CreatedByName = "Shopping creator snapshot"
		d.Entries[3].CreatedAt = "2026-01-01T01:02:03Z"
		d.Entries[3].CompletedByID = idCopy(1)
		d.Entries[3].CompletedByName = "Actual shopper"
		d.Entries[3].CompletedAt = "2026-12-02T23:59:00.123456Z"
		d.Credits[0].AssignedPersonID = idCopy(1)
		d.Credits[0].AssignedPersonName = "Assigned at completion"
		d.Stores = []legacysnapshot.Store{{ID: 9, Name: "Archived market", Active: 0}}
		d.Activities = []legacysnapshot.Activity{{SourceID: 501, EntryID: 20, EntryKey: fixtureKey(999), Kind: "chore", Action: "completed", ActorID: idCopy(0), ActorName: "Unknown historical actor", Title: "Removed chore activity", Cycle: "once"}, {SourceID: 502, EntryID: 10, EntryKey: fixtureKey(10), Kind: "event", Action: "added", ActorID: idCopy(2), ActorName: "Original creator", Title: "Original appointment", OccurredAt: "2020-06-01T07:00:00Z"}}
		d.Preferences = []legacysnapshot.Preference{{PersonID: 1, CalendarMode: "week"}}
		d.Settings = append(d.Settings, legacysnapshot.Setting{Key: "recurrence_v1", Value: []byte("1")}, legacysnapshot.Setting{Key: "shopping_stores_v1", Value: []byte("1")}, legacysnapshot.Setting{Key: "spotify-private-config", Value: []byte("SYNTHETIC_PRIVATE_TOKEN\x00"), Blob: true})
	}
	r := fixtureReport(d, variant)
	return d, r, Options{Namespace: "synthetic.home-hq_1", SnapshotSHA256: r.SnapshotSHA256, SourceTimezone: r.SourceTimezone, HouseholdName: "  Synthetic Home  "}
}
func fixtureReport(d legacysnapshot.Data, variant string) legacysnapshot.Report {
	r := legacysnapshot.Report{SnapshotSHA256: strings.Repeat("a", 64), SchemaSHA256: strings.Repeat("b", 64), Size: 4096, SourceTimezone: "America/New_York", Variant: variant, Tables: map[string]legacysnapshot.Table{}, RetainedCredits: int64(len(d.Credits))}
	for name, n := range map[string]int{"entries": len(d.Entries), "completions": len(d.Completions), "settings": len(d.Settings), "people": len(d.People), "chore_history": len(d.Credits), "entry_activity": len(d.Activities), "shopping_stores": len(d.Stores), "person_preferences": len(d.Preferences)} {
		present := name == "entries" || name == "completions" || name == "settings" || variant != legacysnapshot.VariantBase && (name == "people" || name == "chore_history") || variant == legacysnapshot.VariantCurrent && (name == "entry_activity" || name == "shopping_stores" || name == "person_preferences")
		r.Tables[name] = legacysnapshot.Table{Present: present, Rows: int64(n)}
	}
	r.Tables["weather_cache"] = legacysnapshot.Table{Present: true, Rows: 5}
	return r
}
func mustPlan(t *testing.T, d legacysnapshot.Data, r legacysnapshot.Report, o Options) Plan {
	t.Helper()
	p, e := Build(d, r, o)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func state(t *testing.T, p Plan, key, cycle string) models.ChoreCompletion {
	t.Helper()
	for _, v := range p.Completions {
		if v.EntryKey == key && v.Cycle == cycle {
			return v
		}
	}
	t.Fatal("missing expected completion cycle")
	return models.ChoreCompletion{}
}

func TestBuildThreeVariantsPreservesStateCreditAndSourceIdentity(t *testing.T) {
	for _, variant := range []string{legacysnapshot.VariantBase, legacysnapshot.VariantPeople, legacysnapshot.VariantCurrent} {
		t.Run(variant, func(t *testing.T) {
			d, r, o := plannerFixture(variant)
			p := mustPlan(t, d, r, o)
			if p.Household.Name != "Synthetic Home" || p.Household.Timezone != o.SourceTimezone || p.Household.ID != 1 || p.Household.Version != 1 || !p.Household.CreatedAt.IsZero() || len(p.Events) != 1 || len(p.Chores) != 2 || len(p.Items) != 1 || len(p.Completions) != 3 {
				t.Fatal("first-release household composition changed")
			}
			if p.Events[0].ID != 10 || p.Chores[0].ID != 20 || p.Items[0].ID != 40 || p.Chores[0].Repeat != "daily" || p.Chores[0].Date != "" {
				t.Fatal("source IDs or anchorless daily recurrence changed")
			}
			key := fixtureKey(20)
			if variant == legacysnapshot.VariantBase {
				key = p.Chores[0].EntryKey
				if key == "" || key == fixtureKey(20) || len(p.People) != 0 || len(p.Credits) != 0 {
					t.Fatal("base generated keys/unknown people/credit policy failed")
				}
			}
			uncredited := state(t, p, key, "2026-03-08")
			if !uncredited.Done || uncredited.CompletedByPersonID != nil || uncredited.CompletedByName != "" || uncredited.CompletedAt != nil {
				t.Fatal("uncredited done state invented credit or actor/time")
			}
			if variant != legacysnapshot.VariantBase {
				credited := state(t, p, key, "2026-03-07")
				if len(p.People) != 3 || len(p.Credits) != 3 || credited.CompletedByPersonID == nil || *credited.CompletedByPersonID != 2 || credited.CompletedByName != "Historical helper snapshot" || credited.Day != "2026-03-07" || p.Credits[0].Day != "2026-03-06" || credited.CompletedAt == nil || credited.CompletedAt.Format(time.RFC3339Nano) != "2026-03-08T06:30:00Z" {
					t.Fatal("exact matching retained credit/local day/time/actor did not survive")
				}
				if p.Credits[1].EntryKey == key || p.Credits[1].PersonID != nil || p.Credits[1].PersonName != "Unknown historical helper" {
					t.Fatal("orphan history relinked by reused source ID or unknown helper invented")
				}
				if !p.People[1].Archived || p.People[1].Record.ArchivedAt != nil || !p.People[1].PhotoPresent || p.People[1].Photo == nil || len(p.People[1].Photo) != 0 {
					t.Fatal("archive flag or empty BLOB conflated with invented archive date/NULL")
				}
			}
			if variant == legacysnapshot.VariantCurrent {
				if p.People[2].Record.ChoreEligible || !bytes.Equal(p.People[2].Photo, []byte("SYNTHETIC_PRIVATE_PHOTO")) || !p.Stores[0].Archived || p.Stores[0].Record.ID != 9 || p.Stores[0].Record.ArchivedAt != nil || p.Items[0].StoreID == nil || *p.Items[0].StoreID != 9 {
					t.Fatal("eligibility/photo/archived store assignment lost")
				}
				if p.Events[0].OriginalCreatedAt == nil || p.Events[0].OriginalCreatedAt.Format(time.RFC3339Nano) != "2020-06-01T07:00:00Z" || p.Events[0].CreatedByAccountID != nil || p.Events[0].CreatedByPersonID == nil || *p.Events[0].CreatedByPersonID != 2 || p.Events[0].CreatedByName != "Creator original snapshot" || p.Events[0].PersonName != "Archived assignment snapshot" {
					t.Fatal("creator/assignee/original time/account boundaries lost")
				}
				once := state(t, p, fixtureKey(30), "once")
				if once.CompletedByPersonID != nil || once.CompletedByName != "Unknown one-time entry actor" || once.CompletedAt != nil || once.Day != "2026-12-01" {
					t.Fatal("one-time state improperly enriched from ledger instead of entry metadata")
				}
				if p.Activities[0].ID != 501 || p.Activities[0].EntryVersion != 0 || p.Activities[0].PersonID != nil || p.Activities[0].OccurredAt != nil || p.Activities[0].EntryKey != fixtureKey(999) {
					t.Fatal("orphan activity unknown identity/time/version changed")
				}
				if p.Items[0].CreatedByPersonID == nil || *p.Items[0].CreatedByPersonID != 2 || p.Items[0].CompletedByPersonID == nil || *p.Items[0].CompletedByPersonID != 1 || p.Items[0].CompletedByAccountID != nil || p.Items[0].Quantity != "2 cartons and a spare" {
					t.Fatal("shopping creator/pickup attribution or free quantity changed")
				}
				if !recurrence.Matches(recurrence.Rule{Date: p.Events[0].Date, Repeat: p.Events[0].Repeat, Every: p.Events[0].RepeatEvery}, "2026-02-28") {
					t.Fatal("original month-end clamping changed")
				}
			}
			if p.Counts["chore_completions"] != 3 || p.Counts["calendar_events"] != 1 || p.Counts["shopping_items"] != 1 || p.Counts["legacy_import_settings"] != len(d.Settings) || p.Counts["legacy_import_records"] != len(p.Records) || p.Source.Tables["weather_cache"].Rows != 5 || len(p.Warnings) != 6 {
				t.Fatal("aggregate counts/deferred inventory/policy evidence missing")
			}
			for _, v := range p.Records {
				if v.Entity == "entries" && v.SourceID == 20 {
					if v.TargetID != 20 || v.TargetTable != "chores" || v.TargetKey != key || variant == legacysnapshot.VariantBase && v.SourceKey != "" {
						t.Fatal("source mapping does not distinguish generated from original keys")
					}
				}
			}
		})
	}
}

func TestBuildHistoricalCyclesSurviveScheduleChangesWithoutCreatingStateFromCredit(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
	d.Entries[1].Repeat = ""
	d.Entries[1].Daily = 0
	d.Entries[1].Done = 0
	d.Entries[2].Repeat = "weekly"
	d.Entries[2].Date = "2026-12-02"
	d.Entries[2].Daily = 1
	p := mustPlan(t, d, r, o)
	if len(p.Completions) != 2 || len(p.Credits) != 3 || p.Chores[0].Repeat != "" || p.Chores[1].Repeat != "weekly" {
		t.Fatal("schedule edit discarded history or credit invented completion state")
	}
	state(t, p, fixtureKey(20), "2026-03-07")
	state(t, p, fixtureKey(20), "2026-03-08")
	for _, v := range p.Completions {
		if v.Cycle == "once" {
			t.Fatal("historical once credit created a current recurring completion")
		}
	}
}

func TestBuildOneTimeKnownAndUnknownDayWithoutInventingCredit(t *testing.T) {
	for _, known := range []bool{false, true} {
		t.Run(map[bool]string{false: "unknown", true: "known"}[known], func(t *testing.T) {
			d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
			d.Credits = d.Credits[:2]
			if known {
				d.Entries[2].CompletedAt = "2026-12-03T01:00:00Z"
				d.Entries[2].CompletedByID = idCopy(1)
			} else {
				d.Entries[2].CompletedByID = nil
				d.Entries[2].CompletedByName = ""
			}
			r = fixtureReport(d, r.Variant)
			p := mustPlan(t, d, r, o)
			v := state(t, p, fixtureKey(30), "once")
			if len(p.Credits) != 2 || !v.Done {
				t.Fatal("one-time state created ledger credit")
			}
			if known {
				if v.Day != "2026-12-02" || v.CompletedAt == nil || v.CompletedByPersonID == nil {
					t.Fatal("known one-time local day/actor/time lost")
				}
			} else if v.Day != "" || v.CompletedAt != nil || v.CompletedByPersonID != nil {
				t.Fatal("unknown completion gained an import-time date or attribution")
			}
		})
	}
}

func TestBuildPrivateProvenancePayloadsPhotoHashesAndRawSettings(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
	p := mustPlan(t, d, r, o)
	if len(p.Settings) != len(d.Settings) || len(p.Preferences) != 1 || p.Preferences[0].CalendarMode != "week" {
		t.Fatal("raw settings/preferences were dropped or activated")
	}
	foundPhoto, foundCredit, foundSetting := false, false, false
	for _, v := range p.Records {
		switch {
		case v.Entity == "people" && v.SourceID == 3:
			var raw map[string]any
			if json.Unmarshal([]byte(v.Payload), &raw) != nil {
				t.Fatal("invalid person metadata payload")
			}
			sum := sha256.Sum256([]byte("SYNTHETIC_PRIVATE_PHOTO"))
			if _, exists := raw["Photo"]; exists || raw["PhotoPresent"] != true || raw["PhotoSHA256"] != hex.EncodeToString(sum[:]) || strings.Contains(v.Payload, "SYNTHETIC_PRIVATE_PHOTO") {
				t.Fatal("photo bytes leaked into metadata or hash/presence evidence lost")
			}
			foundPhoto = true
		case v.Entity == "chore_history" && v.SourceID == 102:
			var raw legacysnapshot.Credit
			if json.Unmarshal([]byte(v.Payload), &raw) != nil || raw.EntryID != 20 || raw.EntryKey != fixtureKey(999) {
				t.Fatal("orphan/reused numeric ID provenance lost")
			}
			foundCredit = true
		case v.Entity == "settings" && v.SourceKey == "spotify-private-config":
			var raw legacysnapshot.Setting
			if json.Unmarshal([]byte(v.Payload), &raw) != nil || !raw.Blob || !bytes.Equal(raw.Value, []byte("SYNTHETIC_PRIVATE_TOKEN\x00")) || v.TargetTable != "legacy_import_records" {
				t.Fatal("raw settings bytes/storage type/provenance policy changed")
			}
			foundSetting = true
		}
	}
	if !foundPhoto || !foundCredit || !foundSetting {
		t.Fatal("expected private metadata/provenance mapping missing")
	}
}

func TestBuildDigestIsStableAcrossOrderAndDoesNotAliasInput(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
	p := mustPlan(t, d, r, o)
	slices.Reverse(d.Entries)
	slices.Reverse(d.People)
	slices.Reverse(d.Credits)
	slices.Reverse(d.Completions)
	slices.Reverse(d.Settings)
	slices.Reverse(d.Activities)
	second := mustPlan(t, d, r, o)
	if p.Digest != second.Digest || !reflect.DeepEqual(p, second) || len(p.Digest) != 64 {
		t.Fatal("plan digest depends on input order or runtime time")
	}
	for i := range d.People {
		if len(d.People[i].Photo) > 0 {
			d.People[i].Photo[0] ^= 1
		}
	}
	for i := range d.Settings {
		if len(d.Settings[i].Value) > 0 {
			d.Settings[i].Value[0] ^= 1
		}
	}
	for i := range d.Entries {
		if d.Entries[i].PersonID != nil {
			*d.Entries[i].PersonID = 999
		}
	}
	r.Tables["weather_cache"] = legacysnapshot.Table{Present: true, Rows: 999}
	digest, e := planDigest(p)
	if e != nil || digest != p.Digest {
		t.Fatal("mutating source DTOs/report changed an already-built plan")
	}
	otherD, otherR, otherO := plannerFixture(legacysnapshot.VariantBase)
	base := mustPlan(t, otherD, otherR, otherO)
	otherO.Namespace = "other-source"
	other := mustPlan(t, otherD, otherR, otherO)
	if base.Chores[0].EntryKey == other.Chores[0].EntryKey || base.Digest == other.Digest {
		t.Fatal("generated keys/digest ignored explicit source namespace")
	}
}

func TestBuildMalformedRecordsFailPurePreflightWithRedactedStableErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*legacysnapshot.Data, *legacysnapshot.Report, *Options)
	}{
		{"namespace", func(_ *legacysnapshot.Data, _ *legacysnapshot.Report, o *Options) {
			o.Namespace = "PRIVATE_BAD_NAMESPACE"
		}},
		{"snapshot", func(_ *legacysnapshot.Data, _ *legacysnapshot.Report, o *Options) {
			o.SnapshotSHA256 = strings.Repeat("c", 64)
		}},
		{"timezone", func(_ *legacysnapshot.Data, _ *legacysnapshot.Report, o *Options) { o.SourceTimezone = "Local" }},
		{"household-name", func(_ *legacysnapshot.Data, _ *legacysnapshot.Report, o *Options) { o.HouseholdName = "PRIVATE\nBAD" }},
		{"variant", func(_ *legacysnapshot.Data, r *legacysnapshot.Report, _ *Options) { r.Variant = "PRIVATE_UNSUPPORTED" }},
		{"count", func(_ *legacysnapshot.Data, r *legacysnapshot.Report, _ *Options) {
			r.Tables["entries"] = legacysnapshot.Table{Present: true, Rows: 99}
		}},
		{"people-id", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.People[1].ID = d.People[0].ID }},
		{"people-active", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.People[0].Active = 2 }},
		{"people-eligibility", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.People[0].ChoreEligible = -1 }},
		{"people-name", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.People[0].Name = strings.Repeat("p", 81)
		}},
		{"photo-null-presence", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.People[0].PhotoPresent = false }},
		{"title", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].Title = strings.Repeat("p", 121)
		}},
		{"title-control", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].Title = "PRIVATE\x00TEXT"
		}},
		{"actor-relationship", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].CreatedByID = idCopy(999)
		}},
		{"negative-actor", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].CompletedByID = idCopy(-1)
		}},
		{"store-relationship", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[3].ShopID = idCopy(999) }},
		{"invalid-key", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].EntryKey = "PRIVATE_BAD_KEY"
		}},
		{"duplicate-key", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].EntryKey = d.Entries[1].EntryKey
		}},
		{"date", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[0].Date = "2026-02-30" }},
		{"custom-mask", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].Repeat = "custom"
			d.Entries[0].RepeatDays = 0
		}},
		{"until", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].RepeatUntil = "2025-01-01"
		}},
		{"interval", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[1].RepeatEvery = 100 }},
		{"daily-consistency", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[1].Daily = 0 }},
		{"daily-boolean", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[1].Daily = 2 }},
		{"event-overnight", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].Start = "23:00"
			d.Entries[0].End = "01:00"
		}},
		{"unanchored-weekly", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Entries[1].Repeat = "weekly" }},
		{"shopping-repeat", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[3].Repeat = "daily"
			d.Entries[3].Date = "2026-12-02"
		}},
		{"timestamp", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].CreatedAt = "PRIVATE_BAD_TIME"
		}},
		{"timestamp-utc-year", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Entries[0].CreatedAt = "0001-01-01T00:00:00+14:00"
		}},
		{"credit-cycle", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Credits[0].Cycle = "PRIVATE_BAD_CYCLE"
		}},
		{"credit-day", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Credits[0].Day = "2026-02-30" }},
		{"credit-actor", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Credits[0].PersonID = idCopy(999)
		}},
		{"credit-current-nonchore-key", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Credits[0].EntryKey = d.Entries[0].EntryKey
		}},
		{"credit-timestamp", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Credits[0].CompletedAt = "PRIVATE_BAD_TIME"
		}},
		{"credit-duplicate-cycle", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Credits[1].EntryKey = d.Credits[0].EntryKey
			d.Credits[1].Cycle = d.Credits[0].Cycle
		}},
		{"completion-relationship", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Completions[0].EntryID = 10 }},
		{"completion-date", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Completions[0].Day = "PRIVATE_BAD_DAY"
		}},
		{"completion-duplicate", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Completions[1] = d.Completions[0]
		}},
		{"activity-action", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Activities[0].Action = "PRIVATE_BAD_ACTION"
		}},
		{"activity-current-wrong-kind-key", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Activities[0].EntryKey = d.Entries[3].EntryKey
		}},
		{"activity-time", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Activities[0].OccurredAt = "PRIVATE_BAD_TIME"
		}},
		{"preference-person", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) { d.Preferences[0].PersonID = 999 }},
		{"setting-key", func(d *legacysnapshot.Data, _ *legacysnapshot.Report, _ *Options) {
			d.Settings[0].Key = "PRIVATE\x00KEY"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
			test.change(&d, &r, &o)
			p, e := Build(d, r, o)
			if e == nil || !errors.Is(e, ErrValidation) && !errors.Is(e, ErrOptions) || !reflect.DeepEqual(p, Plan{}) {
				t.Fatal("malformed input escaped atomic pure validation", e)
			}
			if strings.Contains(e.Error(), "PRIVATE") || strings.Contains(e.Error(), "Synthetic") || strings.Contains(e.Error(), "Unknown") {
				t.Fatal("private value escaped validation diagnostics")
			}
		})
	}
}

func TestBuildRetainsEventSeriesWhoseAnchorWallTimeIsInDSTGap(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
	d.Entries[0].Date, d.Entries[0].Start, d.Entries[0].End = "2026-03-08", "02:30", ""
	d.Entries[0].Repeat = "daily"
	p := mustPlan(t, d, r, o)
	event := p.Events[0]
	if event.Date != "2026-03-08" || event.StartTime != "02:30" || event.Repeat != "daily" {
		t.Fatal("DST gap rewrote the series anchor or wall clock")
	}
	zone, e := time.LoadLocation(o.SourceTimezone)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = recurrence.EventTimes(event.Date, event.StartTime, event.EndTime, zone); e == nil {
		t.Fatal("nonexistent anchor occurrence unexpectedly resolved")
	}
	if _, _, _, e = recurrence.EventTimes("2026-03-09", event.StartTime, event.EndTime, zone); e != nil {
		t.Fatal("valid next-day occurrence was lost with its DST-gap anchor", e)
	}
}

func TestBuildBaseOwnerRequiresReconciliationAndStoreTargetCasefoldCollisionBlocks(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantBase)
	d.Entries[1].Owner = "PRIVATE_UNLINKED_PERSON"
	if _, e := Build(d, r, o); !errors.Is(e, ErrValidation) || strings.Contains(e.Error(), "PRIVATE") {
		t.Fatal("base textual person was silently merged or leaked", e)
	}
	d, r, o = plannerFixture(legacysnapshot.VariantCurrent)
	d.Stores = append(d.Stores, legacysnapshot.Store{ID: 10, Name: "Ä", Active: 1}, legacysnapshot.Store{ID: 11, Name: "ä", Active: 0})
	r = fixtureReport(d, r.Variant)
	if _, e := Build(d, r, o); !errors.Is(e, ErrValidation) {
		t.Fatal("target casefold store collision was not blocked", e)
	}
}
