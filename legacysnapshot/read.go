package legacysnapshot

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
)

const maxReadBytes int64 = 256 << 20

// Read returns private typed source records only after the source session has
// closed and complete identity/hash verification has passed. expectedSHA must
// be the canonical lowercase hash from an earlier reviewed Inspect report.
func Read(ctx context.Context, path, sourceTimezone, expectedSHA string) (Data, Report, error) {
	decoded, e := hex.DecodeString(expectedSHA)
	if e != nil || len(decoded) != 32 || strings.ToLower(expectedSHA) != expectedSHA {
		return Data{}, Report{}, ErrExpectedHash
	}
	var data Data
	report, e := inspect(ctx, path, sourceTimezone, expectedSHA, func(db *sql.DB, r Report) error {
		var e error
		data, e = loadData(ctx, db, r, maxReadBytes)
		return e
	})
	if e != nil {
		return Data{}, Report{}, e
	}
	return data, report, nil
}

type readSpec struct {
	table       string
	limit, size int64
	columns     []string
}

func sizeOf[T any]() int64 { return int64(reflect.TypeFor[T]().Size()) }
func readSpecs(variant string) []readSpec {
	entry := []string{"kind", "title", "owner", "routine", "quantity", "date", "start", "end"}
	credit := []string{"entry_key", "cycle", "day", "completed_at", "person_name", "title"}
	if variant != VariantBase {
		entry = append(entry, "entry_key")
	}
	if variant == VariantCurrent {
		entry = append(entry, "created_by_name", "created_at", "completed_by_name", "completed_at", "repeat", "repeat_until", "location")
		credit = append(credit, "assigned_person_name")
	}
	return []readSpec{
		{"entries", 100000, sizeOf[Entry]() + 4*8, entry},
		{"people", 20000, sizeOf[Person](), []string{"name", "photo"}},
		{"completions", 1000000, sizeOf[Completion](), []string{"day"}},
		{"chore_history", 1000000, sizeOf[Credit]() + 2*8, credit},
		{"entry_activity", 1000000, sizeOf[Activity]() + 8, []string{"entry_key", "kind", "action", "actor_name", "title", "occurred_at", "cycle"}},
		{"shopping_stores", 20000, sizeOf[Store](), []string{"name"}},
		{"person_preferences", 100000, sizeOf[Preference](), []string{"calendar_mode"}},
		{"settings", 100000, sizeOf[Setting](), []string{"key", "value"}},
	}
}
func capacity(table string) error { return fmt.Errorf("%w: table %s", ErrCapacity, table) }

// Preflight charges slice backing arrays, conservative nullable-ID allocations,
// and exact raw string/BLOB byte lengths before allocating any returned DTOs.
func preflight(ctx context.Context, db *sql.DB, r Report, maximum int64) error {
	remaining := maximum
	specs := readSpecs(r.Variant)
	for _, spec := range specs {
		count := r.Tables[spec.table].Rows
		if count < 0 || count > spec.limit || count > remaining/spec.size {
			return capacity(spec.table)
		}
		remaining -= count * spec.size
	}
	for _, spec := range specs {
		if !r.Tables[spec.table].Present {
			continue
		}
		fields := make([]string, len(spec.columns))
		for i, col := range spec.columns {
			fields[i] = "coalesce(length(CAST(" + quote(col) + " AS BLOB)),0)"
		}
		rows, e := db.QueryContext(ctx, "SELECT "+strings.Join(fields, ",")+" FROM "+quote(spec.table)+" ORDER BY rowid")
		if e != nil {
			return ErrRead
		}
		lengths := make([]int64, len(fields))
		args := make([]any, len(fields))
		for i := range lengths {
			args[i] = &lengths[i]
		}
		count := int64(0)
		for rows.Next() {
			if e = rows.Scan(args...); e != nil {
				rows.Close()
				return ErrRead
			}
			for _, length := range lengths {
				if length < 0 || length > remaining {
					rows.Close()
					return capacity(spec.table)
				}
				remaining -= length
			}
			count++
			if count > r.Tables[spec.table].Rows {
				rows.Close()
				return ErrChanged
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return ErrRead
		}
		if count != r.Tables[spec.table].Rows {
			return ErrChanged
		}
	}
	return nil
}
func readRows[T any](ctx context.Context, db *sql.DB, r Report, table, query string, scan func(*sql.Rows, *T) error) ([]T, error) {
	if !r.Tables[table].Present {
		return []T{}, nil
	}
	count := r.Tables[table].Rows
	out := make([]T, 0, int(count))
	rows, e := db.QueryContext(ctx, query)
	if e != nil {
		return nil, ErrRead
	}
	defer rows.Close()
	for rows.Next() {
		if int64(len(out)) >= count {
			return nil, ErrChanged
		}
		var value T
		if e = scan(rows, &value); e != nil {
			return nil, ErrRead
		}
		out = append(out, value)
	}
	if rows.Err() != nil {
		return nil, ErrRead
	}
	if int64(len(out)) != count {
		return nil, ErrChanged
	}
	return out, nil
}

// Source column names are fixed internally. Variant projection never invents
// old attribution/timestamps/keys; only missing eligibility defaults to one.
func projection(variant, table string, names ...string) string {
	present := map[string]bool{}
	for _, c := range core(variant)[table].columns {
		present[c.Name] = true
	}
	fields := make([]string, len(names))
	for i, name := range names {
		if present[name] {
			fields[i] = quote(name)
			continue
		}
		switch name {
		case "person_id", "created_by", "completed_by", "shop_id", "assigned_person_id":
			fields[i] = "NULL"
		case "repeat_every", "repeat_days":
			fields[i] = "0"
		case "chore_eligible":
			fields[i] = "1"
		default:
			fields[i] = "''"
		}
	}
	return "SELECT " + strings.Join(fields, ",") + " FROM " + quote(table) + " ORDER BY rowid"
}
func loadData(ctx context.Context, db *sql.DB, r Report, maximum int64) (Data, error) {
	if maximum < 0 || maximum > maxReadBytes {
		return Data{}, ErrCapacity
	}
	if e := preflight(ctx, db, r, maximum); e != nil {
		return Data{}, e
	}
	var out Data
	var e error
	out.Entries, e = readRows(ctx, db, r, "entries", projection(r.Variant, "entries", "id", "daily", "done", "repeat_every", "repeat_days", "person_id", "created_by", "completed_by", "shop_id", "entry_key", "kind", "title", "owner", "routine", "quantity", "date", "start", "end", "repeat", "repeat_until", "location", "created_by_name", "created_at", "completed_by_name", "completed_at"), func(rows *sql.Rows, v *Entry) error {
		return rows.Scan(&v.ID, &v.Daily, &v.Done, &v.RepeatEvery, &v.RepeatDays, &v.PersonID, &v.CreatedByID, &v.CompletedByID, &v.ShopID, &v.EntryKey, &v.Kind, &v.Title, &v.Owner, &v.Routine, &v.Quantity, &v.Date, &v.Start, &v.End, &v.Repeat, &v.RepeatUntil, &v.Location, &v.CreatedByName, &v.CreatedAt, &v.CompletedByName, &v.CompletedAt)
	})
	if e != nil {
		return Data{}, e
	}
	out.People, e = readRows(ctx, db, r, "people", strings.Replace(projection(r.Variant, "people", "id", "active", "chore_eligible", "name", "photo"), " FROM ", ", photo IS NOT NULL FROM ", 1), func(rows *sql.Rows, v *Person) error {
		if e := rows.Scan(&v.ID, &v.Active, &v.ChoreEligible, &v.Name, &v.Photo, &v.PhotoPresent); e != nil {
			return e
		}
		if v.PhotoPresent && v.Photo == nil {
			v.Photo = []byte{}
		}
		return nil
	})
	if e != nil {
		return Data{}, e
	}
	out.Completions, e = readRows(ctx, db, r, "completions", projection(r.Variant, "completions", "entry_id", "day"), func(rows *sql.Rows, v *Completion) error { return rows.Scan(&v.EntryID, &v.Day) })
	if e != nil {
		return Data{}, e
	}
	out.Credits, e = readRows(ctx, db, r, "chore_history", projection(r.Variant, "chore_history", "id", "entry_id", "entry_key", "cycle", "day", "completed_at", "person_name", "title", "assigned_person_name", "person_id", "assigned_person_id"), func(rows *sql.Rows, v *Credit) error {
		return rows.Scan(&v.ID, &v.EntryID, &v.EntryKey, &v.Cycle, &v.Day, &v.CompletedAt, &v.PersonName, &v.Title, &v.AssignedPersonName, &v.PersonID, &v.AssignedPersonID)
	})
	if e != nil {
		return Data{}, e
	}
	out.Activities, e = readRows(ctx, db, r, "entry_activity", projection(r.Variant, "entry_activity", "id", "entry_id", "entry_key", "kind", "action", "actor_name", "title", "occurred_at", "cycle", "actor_id"), func(rows *sql.Rows, v *Activity) error {
		return rows.Scan(&v.SourceID, &v.EntryID, &v.EntryKey, &v.Kind, &v.Action, &v.ActorName, &v.Title, &v.OccurredAt, &v.Cycle, &v.ActorID)
	})
	if e != nil {
		return Data{}, e
	}
	out.Stores, e = readRows(ctx, db, r, "shopping_stores", projection(r.Variant, "shopping_stores", "id", "active", "name"), func(rows *sql.Rows, v *Store) error { return rows.Scan(&v.ID, &v.Active, &v.Name) })
	if e != nil {
		return Data{}, e
	}
	out.Preferences, e = readRows(ctx, db, r, "person_preferences", projection(r.Variant, "person_preferences", "person_id", "calendar_mode"), func(rows *sql.Rows, v *Preference) error { return rows.Scan(&v.PersonID, &v.CalendarMode) })
	if e != nil {
		return Data{}, e
	}
	out.Settings, e = readRows(ctx, db, r, "settings", `SELECT "key","value",typeof("value")='blob' FROM "settings" ORDER BY rowid`, func(rows *sql.Rows, v *Setting) error {
		if e := rows.Scan(&v.Key, &v.Value, &v.Blob); e != nil {
			return e
		}
		if v.Value == nil {
			v.Value = []byte{}
		}
		return nil
	})
	if e != nil {
		return Data{}, e
	}
	return out, nil
}
