package legacyimport

import (
	"app/legacysnapshot"
	"app/models"
	"app/recurrence"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var namespacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

func invalid(table, column string) error {
	return fmt.Errorf("%w: table %s column %s", ErrValidation, table, column)
}
func hashValid(value string, bytes int) bool {
	b, e := hex.DecodeString(value)
	return e == nil && len(b) == bytes && strings.ToLower(value) == value
}
func safeText(value string, maximum int, required bool) bool {
	if !utf8.ValidString(value) || maximum > 0 && utf8.RuneCountInString(value) > maximum || required && strings.TrimSpace(value) == "" {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func validDay(value string) bool {
	d, e := time.Parse("2006-01-02", value)
	return e == nil && d.Year() >= 1 && d.Year() <= 9999 && d.Format("2006-01-02") == value
}
func stamp(value, table, column string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	v, e := time.Parse(time.RFC3339Nano, value)
	if e != nil || v.Year() < 1 || v.Year() > 9999 {
		return nil, invalid(table, column)
	}
	v = v.UTC()
	if v.Year() < 1 || v.Year() > 9999 {
		return nil, invalid(table, column)
	}
	return &v, nil
}
func boolean(v int64) bool   { return v == 0 || v == 1 }
func idCopy(id int64) *int64 { return &id }
func reference(id *int64, known map[int64]bool, table, column string) (*int64, error) {
	if id == nil || *id == 0 {
		return nil, nil
	}
	if *id < 0 || !known[*id] {
		return nil, invalid(table, column)
	}
	return idCopy(*id), nil
}
func bytesCopy(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte{}, value...)
}
func deterministic(namespace, entity string, id int64) string {
	b, _ := json.Marshal(struct {
		Namespace, Entity string
		SourceID          int64
	}{namespace, entity, id})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}
func importFingerprint(opts Options, entity string, id int64) string {
	b, _ := json.Marshal(struct {
		Reserved, Namespace, Snapshot, Entity string
		SourceID                              int64
	}{"legacy-import-v1", opts.Namespace, opts.SnapshotSHA256, entity, id})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func assignmentName(owner string) string {
	if strings.EqualFold(strings.TrimSpace(owner), "Anyone") || strings.EqualFold(strings.TrimSpace(owner), "Household") {
		return "Household"
	}
	return owner
}
func cycleValid(cycle string, blank bool) bool {
	return blank && cycle == "" || cycle == "once" || validDay(cycle)
}
func payload(value any) (string, error) {
	b, e := json.Marshal(value)
	if e != nil {
		return "", ErrValidation
	}
	return string(b), nil
}
func sourceCopy(r legacysnapshot.Report) legacysnapshot.Report {
	r.Tables = cloneTables(r.Tables)
	return r
}
func cloneTables(tables map[string]legacysnapshot.Table) map[string]legacysnapshot.Table {
	out := make(map[string]legacysnapshot.Table, len(tables))
	for name, t := range tables {
		t.Blobs = append([]legacysnapshot.Blob{}, t.Blobs...)
		sort.Slice(t.Blobs, func(i, j int) bool { return t.Blobs[i].Column < t.Blobs[j].Column })
		out[name] = t
	}
	return out
}
func checkReport(data legacysnapshot.Data, r legacysnapshot.Report) error {
	counts := map[string]int{"entries": len(data.Entries), "people": len(data.People), "completions": len(data.Completions), "chore_history": len(data.Credits), "entry_activity": len(data.Activities), "shopping_stores": len(data.Stores), "person_preferences": len(data.Preferences), "settings": len(data.Settings)}
	for table, n := range counts {
		t := r.Tables[table]
		required := table == "entries" || table == "completions" || table == "settings" || r.Variant != legacysnapshot.VariantBase && (table == "people" || table == "chore_history") || r.Variant == legacysnapshot.VariantCurrent && (table == "entry_activity" || table == "shopping_stores" || table == "person_preferences")
		if t.Present != required || t.Rows != int64(n) {
			return invalid(table, "count")
		}
	}
	if r.RetainedCredits != int64(len(data.Credits)) {
		return invalid("chore_history", "count")
	}
	return nil
}

// Build is a pure preflight. It creates no accounts, device permissions, jobs,
// provider configuration, target writes, or source reads. Plans are private.
func Build(data legacysnapshot.Data, report legacysnapshot.Report, opts Options) (Plan, error) {
	opts.HouseholdName = strings.TrimSpace(opts.HouseholdName)
	if !namespacePattern.MatchString(opts.Namespace) || !hashValid(opts.SnapshotSHA256, 32) || opts.SnapshotSHA256 != report.SnapshotSHA256 || opts.SourceTimezone == "" || opts.SourceTimezone == "Local" || opts.SourceTimezone != report.SourceTimezone || !safeText(opts.HouseholdName, 80, true) {
		return Plan{}, ErrOptions
	}
	zone, e := time.LoadLocation(opts.SourceTimezone)
	if e != nil {
		return Plan{}, ErrOptions
	}
	if !hashValid(report.SchemaSHA256, 32) || report.Size <= 0 {
		return Plan{}, ErrOptions
	}
	if report.Variant != legacysnapshot.VariantBase && report.Variant != legacysnapshot.VariantPeople && report.Variant != legacysnapshot.VariantCurrent {
		return Plan{}, invalid("snapshot", "variant")
	}
	if e = checkReport(data, report); e != nil {
		return Plan{}, e
	}
	p := Plan{Options: opts, Source: sourceCopy(report), Household: models.Household{ID: 1, Name: opts.HouseholdName, Timezone: opts.SourceTimezone, Version: 1}, People: []PersonRecord{}, Stores: []StoreRecord{}, Events: []models.CalendarEvent{}, Chores: []models.Chore{}, Completions: []models.ChoreCompletion{}, Credits: []models.ChoreCredit{}, Items: []models.ShoppingItem{}, Activities: []models.EntryActivity{}, Records: []Record{}, Settings: []legacysnapshot.Setting{}, Preferences: []legacysnapshot.Preference{}, Counts: map[string]int{}, Warnings: []string{
		"Weather settings require validated GeoNames identity resolution before activation.",
		"Sports following requires typed provider and team identity review before activation.",
		"Legacy calendar preferences are private provenance; Homebase preferences belong to each browser.",
		"Legacy profiles and browser state do not create accounts, devices or authorization.",
		"Provider caches and deferred module rows remain in the protected source backup; raw settings never activate credentials or providers.",
		"Credit comes only from retained chore history; unknown attribution and times remain unknown. Target timestamps use database precision; exact source timestamp strings remain in private provenance.",
	}}
	add := func(record Record, value any) error {
		var e error
		record.Payload, e = payload(value)
		if e == nil {
			p.Records = append(p.Records, record)
		}
		return e
	}
	people := map[int64]bool{}
	for _, v := range data.People {
		if v.ID <= 0 || v.ID == math.MaxInt64 || people[v.ID] {
			return Plan{}, invalid("people", "id")
		}
		if !boolean(v.Active) {
			return Plan{}, invalid("people", "active")
		}
		if !boolean(v.ChoreEligible) {
			return Plan{}, invalid("people", "chore_eligible")
		}
		if !safeText(v.Name, 80, true) {
			return Plan{}, invalid("people", "name")
		}
		if !v.PhotoPresent && v.Photo != nil {
			return Plan{}, invalid("people", "photo")
		}
		people[v.ID] = true
		photo := bytesCopy(v.Photo)
		if v.PhotoPresent && photo == nil {
			photo = []byte{}
		}
		p.People = append(p.People, PersonRecord{Record: models.Person{ID: v.ID, HouseholdID: 1, Name: v.Name, ChoreEligible: v.ChoreEligible == 1, Version: 1}, Archived: v.Active == 0, PhotoPresent: v.PhotoPresent, Photo: photo})
		photoHash := ""
		if v.PhotoPresent {
			sum := sha256.Sum256(photo)
			photoHash = hex.EncodeToString(sum[:])
		}
		meta := struct {
			ID, Active, ChoreEligible int64
			Name                      string
			PhotoPresent              bool
			PhotoSHA256               string
		}{v.ID, v.Active, v.ChoreEligible, v.Name, v.PhotoPresent, photoHash}
		if e = add(Record{Entity: "people", SourceID: v.ID, TargetTable: "people", TargetID: v.ID}, meta); e != nil {
			return Plan{}, e
		}
	}
	stores, names := map[int64]bool{}, map[string]bool{}
	for _, v := range data.Stores {
		if v.ID <= 0 || v.ID == math.MaxInt64 || stores[v.ID] {
			return Plan{}, invalid("shopping_stores", "id")
		}
		if !boolean(v.Active) {
			return Plan{}, invalid("shopping_stores", "active")
		}
		if !safeText(v.Name, 60, true) {
			return Plan{}, invalid("shopping_stores", "name")
		}
		nameKey := strings.ToLower(v.Name)
		if names[nameKey] {
			return Plan{}, invalid("shopping_stores", "name")
		}
		stores[v.ID], names[nameKey] = true, true
		target := models.ShoppingStore{ID: v.ID, HouseholdID: 1, Version: 1, Name: v.Name, NameKey: nameKey, CreateKey: deterministic(opts.Namespace, "shopping_stores", v.ID), CreateFingerprint: importFingerprint(opts, "shopping_stores", v.ID)}
		p.Stores = append(p.Stores, StoreRecord{Record: target, Archived: v.Active == 0})
		if e = add(Record{Entity: "shopping_stores", SourceID: v.ID, TargetTable: "shopping_stores", TargetID: v.ID, TargetKey: target.CreateKey}, v); e != nil {
			return Plan{}, e
		}
	}
	entries := map[int64]legacysnapshot.Entry{}
	keys := map[string]bool{}
	keyKinds := map[string]string{}
	entryKeys := map[int64]string{}
	rules := map[int64]recurrence.Rule{}
	for _, v := range data.Entries {
		if v.ID <= 0 || v.ID == math.MaxInt64 {
			return Plan{}, invalid("entries", "id")
		}
		if _, ok := entries[v.ID]; ok {
			return Plan{}, invalid("entries", "id")
		}
		entries[v.ID] = v
		if !boolean(v.Daily) {
			return Plan{}, invalid("entries", "daily")
		}
		if !boolean(v.Done) {
			return Plan{}, invalid("entries", "done")
		}
		for _, t := range []struct {
			name, value string
			max         int
			required    bool
		}{{"title", v.Title, 120, true}, {"owner", v.Owner, 80, false}, {"quantity", v.Quantity, 80, false}, {"routine", v.Routine, 80, false}, {"location", v.Location, 160, false}, {"created_by_name", v.CreatedByName, 80, false}, {"completed_by_name", v.CompletedByName, 80, false}} {
			if !safeText(t.value, t.max, t.required) {
				return Plan{}, invalid("entries", t.name)
			}
		}
		for _, t := range []struct{ name, value string }{{"start", v.Start}, {"end", v.End}, {"repeat", v.Repeat}, {"repeat_until", v.RepeatUntil}} {
			if !utf8.ValidString(t.value) {
				return Plan{}, invalid("entries", t.name)
			}
		}
		if v.Kind != "event" && v.Kind != "chore" && v.Kind != "shopping" {
			return Plan{}, invalid("entries", "kind")
		}
		if v.Date != "" && !validDay(v.Date) {
			return Plan{}, invalid("entries", "date")
		}
		person, e := reference(v.PersonID, people, "entries", "person_id")
		if e != nil {
			return Plan{}, e
		}
		creator, e := reference(v.CreatedByID, people, "entries", "created_by")
		if e != nil {
			return Plan{}, e
		}
		completer, e := reference(v.CompletedByID, people, "entries", "completed_by")
		if e != nil {
			return Plan{}, e
		}
		shop, e := reference(v.ShopID, stores, "entries", "shop_id")
		if e != nil {
			return Plan{}, e
		}
		created, e := stamp(v.CreatedAt, "entries", "created_at")
		if e != nil {
			return Plan{}, e
		}
		completed, e := stamp(v.CompletedAt, "entries", "completed_at")
		if e != nil {
			return Plan{}, e
		}
		key := v.EntryKey
		if report.Variant == legacysnapshot.VariantBase {
			if key != "" || person != nil || !householdOwner(v.Owner) {
				return Plan{}, invalid("entries", "owner")
			}
			key = deterministic(opts.Namespace, "entries", v.ID)
		} else if !hashValid(key, 16) {
			return Plan{}, invalid("entries", "entry_key")
		}
		if keys[key] {
			return Plan{}, invalid("entries", "entry_key")
		}
		keys[key] = true
		keyKinds[key] = v.Kind
		entryKeys[v.ID] = key
		rule := recurrence.Rule{Date: v.Date, Repeat: v.Repeat, Every: int(v.RepeatEvery), Days: int(v.RepeatDays), Until: v.RepeatUntil}
		if int64(rule.Every) != v.RepeatEvery || int64(rule.Days) != v.RepeatDays {
			return Plan{}, invalid("entries", "repeat_every")
		}
		if v.Kind == "chore" && rule.Repeat == "" && v.Daily == 1 {
			rule.Repeat = "daily"
		}
		rule = recurrence.Normalize(rule)
		if e = recurrence.Validate(rule, true); e != nil {
			return Plan{}, invalid("entries", "repeat")
		}
		if v.Kind != "chore" && v.Daily != 0 {
			return Plan{}, invalid("entries", "daily")
		}
		if v.Kind == "chore" && rule.Repeat != "" && v.Daily != 1 {
			return Plan{}, invalid("entries", "daily")
		}
		if v.Kind == "shopping" && rule.Repeat != "" {
			return Plan{}, invalid("entries", "repeat")
		}
		rules[v.ID] = rule
		fingerprint := importFingerprint(opts, "entries", v.ID)
		targetTable := ""
		switch v.Kind {
		case "event":
			if !validDay(v.Date) {
				return Plan{}, invalid("entries", "date")
			}
			if e = recurrence.Validate(rule, false); e != nil {
				return Plan{}, invalid("entries", "repeat")
			}
			// Preserve a structurally valid series even when its anchor's wall
			// clock falls in a household DST gap. Calendar reads skip only the
			// nonexistent occurrence and retain subsequent valid occurrences.
			if _, _, _, e = recurrence.EventTimes(v.Date, v.Start, v.End, time.UTC); e != nil {
				return Plan{}, invalid("entries", "start")
			}
			p.Events = append(p.Events, models.CalendarEvent{ID: v.ID, HouseholdID: 1, Version: 1, EntryKey: key, CreateFingerprint: fingerprint, Title: v.Title, Date: v.Date, StartTime: v.Start, EndTime: v.End, Location: v.Location, Repeat: rule.Repeat, RepeatEvery: rule.Every, RepeatDays: rule.Days, RepeatUntil: rule.Until, PersonID: person, PersonName: assignmentName(v.Owner), CreatedByPersonID: creator, CreatedByName: v.CreatedByName, OriginalCreatedAt: created})
			targetTable = "calendar_events"
		case "chore":
			if v.Routine != "Morning" && v.Routine != "Afternoon" && v.Routine != "Evening" {
				return Plan{}, invalid("entries", "routine")
			}
			p.Chores = append(p.Chores, models.Chore{ID: v.ID, HouseholdID: 1, Version: 1, EntryKey: key, CreateFingerprint: fingerprint, Title: v.Title, Routine: v.Routine, Date: v.Date, Repeat: rule.Repeat, RepeatEvery: rule.Every, RepeatDays: rule.Days, RepeatUntil: rule.Until, PersonID: person, PersonName: assignmentName(v.Owner), CreatedByPersonID: creator, CreatedByName: v.CreatedByName, OriginalCreatedAt: created})
			targetTable = "chores"
		case "shopping":
			p.Items = append(p.Items, models.ShoppingItem{ID: v.ID, HouseholdID: 1, Version: 1, EntryKey: key, CreateFingerprint: fingerprint, Title: v.Title, Quantity: v.Quantity, StoreID: shop, Done: v.Done == 1, CreatedByPersonID: creator, CreatedByName: v.CreatedByName, OriginalCreatedAt: created, CompletedByPersonID: completer, CompletedByName: v.CompletedByName, CompletedAt: completed})
			targetTable = "shopping_items"
		}
		if e = add(Record{Entity: "entries", SourceID: v.ID, SourceKey: v.EntryKey, TargetTable: targetTable, TargetID: v.ID, TargetKey: key}, v); e != nil {
			return Plan{}, e
		}
	}
	creditIDs := map[int64]bool{}
	creditByCycle := map[string]models.ChoreCredit{}
	for _, v := range data.Credits {
		if v.ID <= 0 || v.ID == math.MaxInt64 || creditIDs[v.ID] {
			return Plan{}, invalid("chore_history", "id")
		}
		creditIDs[v.ID] = true
		if v.EntryID <= 0 {
			return Plan{}, invalid("chore_history", "entry_id")
		}
		if !hashValid(v.EntryKey, 16) {
			return Plan{}, invalid("chore_history", "entry_key")
		}
		if kind, ok := keyKinds[v.EntryKey]; ok && kind != "chore" {
			return Plan{}, invalid("chore_history", "entry_key")
		}
		if !cycleValid(v.Cycle, false) {
			return Plan{}, invalid("chore_history", "cycle")
		}
		if !validDay(v.Day) {
			return Plan{}, invalid("chore_history", "day")
		}
		for _, t := range []struct {
			name, value string
			max         int
			required    bool
		}{{"person_name", v.PersonName, 80, false}, {"assigned_person_name", v.AssignedPersonName, 80, false}, {"title", v.Title, 120, true}} {
			if !safeText(t.value, t.max, t.required) {
				return Plan{}, invalid("chore_history", t.name)
			}
		}
		person, e := reference(v.PersonID, people, "chore_history", "person_id")
		if e != nil {
			return Plan{}, e
		}
		assigned, e := reference(v.AssignedPersonID, people, "chore_history", "assigned_person_id")
		if e != nil {
			return Plan{}, e
		}
		at, e := stamp(v.CompletedAt, "chore_history", "completed_at")
		if e != nil {
			return Plan{}, e
		}
		cycleKey := v.EntryKey + ":" + v.Cycle
		if _, ok := creditByCycle[cycleKey]; ok {
			return Plan{}, invalid("chore_history", "cycle")
		}
		target := models.ChoreCredit{ID: v.ID, EntryKey: v.EntryKey, Cycle: v.Cycle, Day: v.Day, Title: v.Title, PersonID: person, PersonName: v.PersonName, AssignedPersonID: assigned, AssignedPersonName: v.AssignedPersonName, CompletedAt: at}
		creditByCycle[cycleKey] = target
		p.Credits = append(p.Credits, target)
		if e = add(Record{Entity: "chore_history", SourceID: v.ID, SourceKey: v.EntryKey, TargetTable: "chore_credits", TargetID: v.ID, TargetKey: v.EntryKey, Cycle: v.Cycle}, v); e != nil {
			return Plan{}, e
		}
	}
	completionKeys := map[string]bool{}
	for _, v := range data.Completions {
		entry, ok := entries[v.EntryID]
		if !ok || entry.Kind != "chore" {
			return Plan{}, invalid("completions", "entry_id")
		}
		if !validDay(v.Day) {
			return Plan{}, invalid("completions", "day")
		}
		key := entryKeys[v.EntryID]
		cycleKey := key + ":" + v.Day
		if completionKeys[cycleKey] {
			return Plan{}, invalid("completions", "day")
		}
		completionKeys[cycleKey] = true
		target := models.ChoreCompletion{ChoreID: v.EntryID, Version: 1, EntryKey: key, Cycle: v.Day, Day: v.Day, Done: true}
		if credit, ok := creditByCycle[cycleKey]; ok {
			target.CompletedByPersonID = credit.PersonID
			target.CompletedByName = credit.PersonName
			target.CompletedAt = credit.CompletedAt
		}
		p.Completions = append(p.Completions, target)
		meta := struct {
			EntryID    int64
			Day, Cycle string
		}{v.EntryID, v.Day, v.Day}
		if e = add(Record{Entity: "completions", SourceKey: strconv.FormatInt(v.EntryID, 10) + "/" + v.Day, TargetTable: "chore_completions", TargetKey: key, Cycle: v.Day}, meta); e != nil {
			return Plan{}, e
		}
	}
	for _, entry := range data.Entries {
		if entry.Kind != "chore" || rules[entry.ID].Repeat != "" || entry.Done != 1 {
			continue
		}
		key := entryKeys[entry.ID]
		person, e := reference(entry.CompletedByID, people, "entries", "completed_by")
		if e != nil {
			return Plan{}, e
		}
		at, e := stamp(entry.CompletedAt, "entries", "completed_at")
		if e != nil {
			return Plan{}, e
		}
		day := ""
		if credit, ok := creditByCycle[key+":once"]; ok {
			day = credit.Day
		} else if at != nil {
			day = at.In(zone).Format("2006-01-02")
		}
		p.Completions = append(p.Completions, models.ChoreCompletion{ChoreID: entry.ID, Version: 1, EntryKey: key, Cycle: "once", Day: day, Done: true, CompletedByPersonID: person, CompletedByName: entry.CompletedByName, CompletedAt: at})
		meta := struct {
			EntryID                      int64
			Cycle                        string
			Done                         int64
			CompletedByID                *int64
			CompletedByName, CompletedAt string
		}{entry.ID, "once", entry.Done, entry.CompletedByID, entry.CompletedByName, entry.CompletedAt}
		if e = add(Record{Entity: "entry_done", SourceID: entry.ID, SourceKey: entry.EntryKey, TargetTable: "chore_completions", TargetKey: key, Cycle: "once"}, meta); e != nil {
			return Plan{}, e
		}
	}
	activityIDs := map[int64]bool{}
	for _, v := range data.Activities {
		if v.SourceID <= 0 || v.SourceID == math.MaxInt64 || activityIDs[v.SourceID] {
			return Plan{}, invalid("entry_activity", "id")
		}
		activityIDs[v.SourceID] = true
		if v.EntryID <= 0 {
			return Plan{}, invalid("entry_activity", "entry_id")
		}
		if !hashValid(v.EntryKey, 16) {
			return Plan{}, invalid("entry_activity", "entry_key")
		}
		if v.Kind != "event" && v.Kind != "chore" && v.Kind != "shopping" {
			return Plan{}, invalid("entry_activity", "kind")
		}
		if kind, ok := keyKinds[v.EntryKey]; ok && kind != v.Kind {
			return Plan{}, invalid("entry_activity", "entry_key")
		}
		if v.Action != "added" && v.Action != "updated" && v.Action != "completed" && v.Action != "reopened" && v.Action != "removed" {
			return Plan{}, invalid("entry_activity", "action")
		}
		if !cycleValid(v.Cycle, true) {
			return Plan{}, invalid("entry_activity", "cycle")
		}
		if !safeText(v.Title, 120, true) {
			return Plan{}, invalid("entry_activity", "title")
		}
		if !safeText(v.ActorName, 80, false) {
			return Plan{}, invalid("entry_activity", "actor_name")
		}
		person, e := reference(v.ActorID, people, "entry_activity", "actor_id")
		if e != nil {
			return Plan{}, e
		}
		at, e := stamp(v.OccurredAt, "entry_activity", "occurred_at")
		if e != nil {
			return Plan{}, e
		}
		p.Activities = append(p.Activities, models.EntryActivity{ID: v.SourceID, EntryKey: v.EntryKey, Kind: v.Kind, Action: v.Action, Title: v.Title, PersonID: person, PersonName: v.ActorName, Cycle: v.Cycle, OccurredAt: at})
		if e = add(Record{Entity: "entry_activity", SourceID: v.SourceID, SourceKey: v.EntryKey, TargetTable: "entry_activities", TargetID: v.SourceID, TargetKey: v.EntryKey, Cycle: v.Cycle}, v); e != nil {
			return Plan{}, e
		}
	}
	prefIDs := map[int64]bool{}
	for _, v := range data.Preferences {
		if v.PersonID <= 0 || !people[v.PersonID] || prefIDs[v.PersonID] {
			return Plan{}, invalid("person_preferences", "person_id")
		}
		prefIDs[v.PersonID] = true
		if !safeText(v.CalendarMode, 255, false) {
			return Plan{}, invalid("person_preferences", "calendar_mode")
		}
		p.Preferences = append(p.Preferences, v)
		if e = add(Record{Entity: "person_preferences", SourceKey: strconv.FormatInt(v.PersonID, 10), TargetTable: "legacy_import_records"}, v); e != nil {
			return Plan{}, e
		}
	}
	settingKeys := map[string]bool{}
	for _, v := range data.Settings {
		if !safeText(v.Key, 0, false) || settingKeys[v.Key] {
			return Plan{}, invalid("settings", "key")
		}
		settingKeys[v.Key] = true
		v.Value = bytesCopy(v.Value)
		if v.Value == nil {
			v.Value = []byte{}
		}
		p.Settings = append(p.Settings, v)
		if e = add(Record{Entity: "settings", SourceKey: v.Key, TargetTable: "legacy_import_records"}, v); e != nil {
			return Plan{}, e
		}
	}
	normalizePlan(&p)
	p.Counts = map[string]int{"households": 1, "legacy_imports": 1, "people": len(p.People), "person_photos": 0, "shopping_stores": len(p.Stores), "calendar_events": len(p.Events), "chores": len(p.Chores), "chore_completions": len(p.Completions), "chore_credits": len(p.Credits), "shopping_items": len(p.Items), "entry_activities": len(p.Activities), "legacy_import_records": len(p.Records), "legacy_import_settings": len(p.Settings), "legacy_import_preferences": len(p.Preferences)}
	for _, v := range p.People {
		if v.PhotoPresent {
			p.Counts["person_photos"]++
		}
	}
	p.Digest, e = planDigest(p)
	if e != nil {
		return Plan{}, e
	}
	return p, nil
}
func householdOwner(owner string) bool {
	v := strings.TrimSpace(owner)
	return v == "" || strings.EqualFold(v, "Anyone") || strings.EqualFold(v, "Household")
}
func normalizePlan(p *Plan) {
	sort.Slice(p.People, func(i, j int) bool { return p.People[i].Record.ID < p.People[j].Record.ID })
	sort.Slice(p.Stores, func(i, j int) bool { return p.Stores[i].Record.ID < p.Stores[j].Record.ID })
	sort.Slice(p.Events, func(i, j int) bool { return p.Events[i].ID < p.Events[j].ID })
	sort.Slice(p.Chores, func(i, j int) bool { return p.Chores[i].ID < p.Chores[j].ID })
	sort.Slice(p.Items, func(i, j int) bool { return p.Items[i].ID < p.Items[j].ID })
	sort.Slice(p.Credits, func(i, j int) bool { return p.Credits[i].ID < p.Credits[j].ID })
	sort.Slice(p.Activities, func(i, j int) bool { return p.Activities[i].ID < p.Activities[j].ID })
	sort.Slice(p.Completions, func(i, j int) bool {
		a, b := p.Completions[i], p.Completions[j]
		if a.EntryKey != b.EntryKey {
			return a.EntryKey < b.EntryKey
		}
		return a.Cycle < b.Cycle
	})
	sort.Slice(p.Settings, func(i, j int) bool { return p.Settings[i].Key < p.Settings[j].Key })
	sort.Slice(p.Preferences, func(i, j int) bool { return p.Preferences[i].PersonID < p.Preferences[j].PersonID })
	sort.Slice(p.Records, func(i, j int) bool {
		a, b := p.Records[i], p.Records[j]
		if a.Entity != b.Entity {
			return a.Entity < b.Entity
		}
		if a.SourceID != b.SourceID {
			return a.SourceID < b.SourceID
		}
		if a.SourceKey != b.SourceKey {
			return a.SourceKey < b.SourceKey
		}
		if a.TargetKey != b.TargetKey {
			return a.TargetKey < b.TargetKey
		}
		return a.Cycle < b.Cycle
	})
}
