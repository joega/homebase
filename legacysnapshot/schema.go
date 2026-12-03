package legacysnapshot

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type column struct {
	CID        int
	Name, Type string
	NotNull    int
	Default    sql.NullString
	PK, Hidden int
}
type object struct {
	Type, Name, Table string
	SQL               sql.NullString
}
type specification struct {
	columns []column
	unique  [][]string
}

func cols(text string) []column {
	out := []column{}
	for _, raw := range strings.Fields(text) {
		parts := strings.Split(raw, ":")
		c := column{Name: parts[0], Type: parts[1]}
		for _, flag := range parts[2:] {
			switch flag {
			case "n":
				c.NotNull = 1
			case "p":
				c.PK = 1
			case "p2":
				c.PK = 2
			}
		}
		out = append(out, c)
	}
	return out
}
func entryColumns() []column {
	return cols("id:INTEGER:p kind:TEXT:n title:TEXT:n owner:TEXT:n routine:TEXT:n quantity:TEXT:n date:TEXT:n start:TEXT:n end:TEXT:n daily:INTEGER:n done:INTEGER:n")
}
func peopleColumns() []column { return cols("id:INTEGER:p name:TEXT:n active:INTEGER:n photo:BLOB") }
func historyColumns() []column {
	return cols("id:INTEGER:p entry_key:TEXT:n entry_id:INTEGER:n cycle:TEXT:n day:TEXT:n completed_at:TEXT:n person_id:INTEGER person_name:TEXT:n title:TEXT:n")
}

func core(variant string) map[string]specification {
	out := map[string]specification{
		"entries":     {columns: entryColumns()},
		"completions": {columns: cols("entry_id:INTEGER:n:p day:TEXT:n:p2")},
		"settings":    {columns: cols("key:TEXT:p value:TEXT:n")},
	}
	if variant == VariantBase {
		return out
	}
	e := out["entries"]
	e.columns = append(e.columns, cols("person_id:INTEGER entry_key:TEXT:n")...)
	out["entries"] = e
	out["people"] = specification{columns: peopleColumns(), unique: [][]string{{"name"}}}
	out["chore_history"] = specification{columns: historyColumns(), unique: [][]string{{"entry_key", "cycle"}}}
	if variant == VariantPeople {
		return out
	}
	p := out["people"]
	p.columns = append(p.columns, cols("chore_eligible:INTEGER:n")...)
	out["people"] = p
	e = out["entries"]
	e.columns = append(e.columns, cols("created_by:INTEGER created_by_name:TEXT:n created_at:TEXT:n completed_by:INTEGER completed_by_name:TEXT:n completed_at:TEXT:n repeat:TEXT:n repeat_every:INTEGER:n repeat_days:INTEGER:n repeat_until:TEXT:n location:TEXT:n shop_id:INTEGER")...)
	out["entries"] = e
	h := out["chore_history"]
	h.columns = append(h.columns, cols("assigned_person_id:INTEGER assigned_person_name:TEXT:n")...)
	out["chore_history"] = h
	out["person_preferences"] = specification{columns: cols("person_id:INTEGER:p calendar_mode:TEXT:n")}
	out["entry_activity"] = specification{columns: cols("id:INTEGER:p entry_key:TEXT:n entry_id:INTEGER:n kind:TEXT:n action:TEXT:n actor_id:INTEGER actor_name:TEXT:n title:TEXT:n occurred_at:TEXT:n cycle:TEXT:n")}
	out["shopping_stores"] = specification{columns: cols("id:INTEGER:p name:TEXT:n active:INTEGER:n"), unique: [][]string{{"name"}}}
	return out
}

func deferred() map[string]specification {
	return map[string]specification{
		"weather_cache":           {columns: cols("location_key:TEXT:p body:TEXT:n")},
		"sports_cache":            {columns: cols("team:TEXT:p body:BLOB:n")},
		"sports_logos":            {columns: cols("team:TEXT:p body:BLOB:n")},
		"spotify_private":         {columns: cols("key:TEXT:p body:BLOB:n")},
		"spotify_profile_epochs":  {columns: cols("person_id:INTEGER:p revision:TEXT:n")},
		"media_devices":           {columns: cols("id:TEXT:p body:BLOB:n")},
		"media_credentials":       {columns: cols("id:TEXT:p body:BLOB:n")},
		"notes":                   {columns: cols("id:INTEGER:p title:TEXT:n body:TEXT:n color:TEXT:n author_id:INTEGER author_name:TEXT:n recipient_id:INTEGER recipient_name:TEXT:n pinned:INTEGER:n archived:INTEGER:n version:INTEGER:n created_at:TEXT:n updated_at:TEXT:n archived_at:TEXT:n create_key:TEXT:n"), unique: [][]string{{"create_key"}}},
		"recipes":                 {columns: cols("id:INTEGER:p version:INTEGER:n title:TEXT:n body:TEXT:n provider_ref:TEXT:n create_key:TEXT:n photo:BLOB active:INTEGER:n favorite:INTEGER:n last_cooked:TEXT:n")},
		"recipe_cache":            {columns: cols("key:TEXT:p body:BLOB:n expires_at:TEXT:n")},
		"recipe_drafts":           {columns: cols("token:TEXT:p owner:TEXT:n body:TEXT:n photo:BLOB created_at:TEXT:n")},
		"recipe_shopping_batches": {columns: cols("token:TEXT:p recipe_id:INTEGER:n digest:TEXT:n added:INTEGER:n created_at:TEXT:n")},
	}
}
func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func schemaError(table, col string) error {
	// Unknown schema object names can themselves contain private strings.
	// Include diagnostics only from the fixed supported identifier vocabulary.
	known := core(VariantCurrent)
	for name, spec := range deferred() {
		known[name] = spec
	}
	known["sqlite_sequence"] = specification{columns: cols("name:TEXT seq:INTEGER")}
	spec, ok := known[table]
	if !ok {
		return ErrSchema
	}
	if col != "" {
		safe := false
		for _, candidate := range spec.columns {
			safe = safe || candidate.Name == col
		}
		if !safe {
			col = ""
		}
	}
	if col != "" {
		return fmt.Errorf("%w: table %s column %s", ErrSchema, table, col)
	}
	return fmt.Errorf("%w: table %s", ErrSchema, table)
}
func readColumns(ctx context.Context, db *sql.DB, table string) ([]column, error) {
	rows, e := db.QueryContext(ctx, "PRAGMA table_xinfo("+quote(table)+")")
	if e != nil {
		return nil, ErrSchema
	}
	defer rows.Close()
	out := []column{}
	for rows.Next() {
		var c column
		if e = rows.Scan(&c.CID, &c.Name, &c.Type, &c.NotNull, &c.Default, &c.PK, &c.Hidden); e != nil {
			return nil, ErrSchema
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		return nil, ErrSchema
	}
	return out, nil
}
func uniqueColumns(ctx context.Context, db *sql.DB, table string) ([][]string, error) {
	rows, e := db.QueryContext(ctx, "PRAGMA index_list("+quote(table)+")")
	if e != nil {
		return nil, ErrSchema
	}
	names := []string{}
	for rows.Next() {
		var seq, unique, partial int
		var name, origin string
		if e = rows.Scan(&seq, &name, &unique, &origin, &partial); e != nil {
			rows.Close()
			return nil, ErrSchema
		}
		if unique == 1 && partial == 0 {
			names = append(names, name)
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, ErrSchema
	}
	out := [][]string{}
	for _, name := range names {
		rows, e := db.QueryContext(ctx, "PRAGMA index_info("+quote(name)+")")
		if e != nil {
			return nil, ErrSchema
		}
		columns := []string{}
		for rows.Next() {
			var seq, cid int
			var col sql.NullString
			if e = rows.Scan(&seq, &cid, &col); e != nil {
				rows.Close()
				return nil, ErrSchema
			}
			if !col.Valid {
				rows.Close()
				return nil, ErrSchema
			}
			columns = append(columns, col.String)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, ErrSchema
		}
		out = append(out, columns)
	}
	return out, nil
}
func validateTable(ctx context.Context, db *sql.DB, table string, spec specification, actual []column) error {
	if len(actual) != len(spec.columns) {
		return schemaError(table, "")
	}
	byName := map[string]column{}
	for _, c := range actual {
		byName[c.Name] = c
	}
	for _, want := range spec.columns {
		got, ok := byName[want.Name]
		if !ok || strings.ToUpper(got.Type) != want.Type || got.NotNull != want.NotNull || got.PK != want.PK || got.Hidden != 0 {
			return schemaError(table, want.Name)
		}
	}
	unique, e := uniqueColumns(ctx, db, table)
	if e != nil {
		return e
	}
	for _, want := range spec.unique {
		found := false
		for _, got := range unique {
			if strings.Join(got, "\x00") == strings.Join(want, "\x00") {
				found = true
			}
		}
		if !found {
			return schemaError(table, want[0])
		}
	}
	return nil
}

func validateForeign(ctx context.Context, db *sql.DB, table, variant string) error {
	want := map[string][]string{
		"completions":             {"entry_id:entries:id:CASCADE"},
		"chore_history":           {"person_id:people:id:NO ACTION"},
		"person_preferences":      {"person_id:people:id:NO ACTION"},
		"entry_activity":          {"actor_id:people:id:NO ACTION"},
		"notes":                   {"author_id:people:id:SET NULL", "recipient_id:people:id:SET NULL"},
		"media_credentials":       {"id:media_devices:id:CASCADE"},
		"recipe_shopping_batches": {"recipe_id:recipes:id:NO ACTION"},
	}
	if variant != VariantBase {
		want["entries"] = []string{"person_id:people:id:NO ACTION"}
	}
	if variant == VariantCurrent {
		want["entries"] = append(want["entries"], "created_by:people:id:NO ACTION", "completed_by:people:id:NO ACTION", "shop_id:shopping_stores:id:NO ACTION")
		want["chore_history"] = append(want["chore_history"], "assigned_person_id:people:id:NO ACTION")
	}
	rows, e := db.QueryContext(ctx, "PRAGMA foreign_key_list("+quote(table)+")")
	if e != nil {
		return ErrSchema
	}
	defer rows.Close()
	actual := []string{}
	for rows.Next() {
		var id, seq int
		var parent, from, to, update, remove, match string
		if rows.Scan(&id, &seq, &parent, &from, &to, &update, &remove, &match) != nil || seq != 0 || update != "NO ACTION" || match != "NONE" {
			return schemaError(table, "")
		}
		actual = append(actual, from+":"+parent+":"+to+":"+remove)
	}
	if rows.Err() != nil {
		return ErrSchema
	}
	sort.Strings(actual)
	sort.Strings(want[table])
	if strings.Join(actual, "\x00") != strings.Join(want[table], "\x00") {
		return schemaError(table, "")
	}
	return nil
}

func inspectSchema(ctx context.Context, db *sql.DB) (string, string, map[string][]column, error) {
	rows, e := db.QueryContext(ctx, "SELECT type,name,tbl_name,sql FROM sqlite_master ORDER BY type,name")
	if e != nil {
		return "", "", nil, ErrSchema
	}
	objects := []object{}
	for rows.Next() {
		var o object
		if e = rows.Scan(&o.Type, &o.Name, &o.Table, &o.SQL); e != nil {
			rows.Close()
			return "", "", nil, ErrSchema
		}
		objects = append(objects, o)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", "", nil, ErrSchema
	}
	tables := map[string][]column{}
	known := core(VariantCurrent)
	for name, spec := range deferred() {
		known[name] = spec
	}
	known["sqlite_sequence"] = specification{columns: cols("name: seq:")}
	indexes := map[string]bool{"entries_kind_date": true, "chore_history_person_day": true, "chore_history_day_person": true, "entry_activity_person_time": true, "notes_board_order": true, "recipes_provider": true, "recipes_create_key": true}
	for _, o := range objects {
		if o.Type == "table" {
			upper := strings.ToUpper(o.SQL.String)
			if strings.Contains(upper, "WITHOUT ROWID") || strings.Contains(upper, "CREATE VIRTUAL TABLE") {
				return "", "", nil, ErrSchema
			}
			if _, ok := known[o.Name]; !ok {
				return "", "", nil, ErrSchema
			}
			c, e := readColumns(ctx, db, o.Name)
			if e != nil {
				return "", "", nil, e
			}
			tables[o.Name] = c
		} else if o.Type != "index" || !indexes[o.Name] && !strings.HasPrefix(o.Name, "sqlite_autoindex_") {
			return "", "", nil, ErrSchema
		}
	}
	if _, ok := tables["settings"]; !ok {
		return "", "", nil, schemaError("settings", "")
	}
	if e = validateTable(ctx, db, "settings", core(VariantBase)["settings"], tables["settings"]); e != nil {
		return "", "", nil, e
	}
	markers := map[string]bool{}
	for _, key := range []string{"people_v1", "recurrence_v1", "shopping_stores_v1"} {
		var value string
		e = db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&value)
		if e == sql.ErrNoRows {
			continue
		}
		if e != nil || value != "1" {
			return "", "", nil, ErrSchema
		}
		markers[key] = true
	}
	variant := VariantBase
	if markers["people_v1"] {
		variant = VariantPeople
	}
	if markers["recurrence_v1"] || markers["shopping_stores_v1"] {
		if !markers["people_v1"] || !markers["recurrence_v1"] || !markers["shopping_stores_v1"] {
			return "", "", nil, ErrSchema
		}
		variant = VariantCurrent
	}
	expected := core(variant)
	for name, spec := range expected {
		actual, ok := tables[name]
		if !ok {
			return "", "", nil, schemaError(name, "")
		}
		if e = validateTable(ctx, db, name, spec, actual); e != nil {
			return "", "", nil, e
		}
	}
	for name, actual := range tables {
		if _, ok := expected[name]; ok {
			continue
		}
		spec, ok := deferred()[name]
		if name == "sqlite_sequence" {
			spec, ok = known[name]
		}
		if !ok {
			return "", "", nil, schemaError(name, "")
		}
		if e = validateTable(ctx, db, name, spec, actual); e != nil {
			return "", "", nil, e
		}
	}
	for name := range tables {
		if e = validateForeign(ctx, db, name, variant); e != nil {
			return "", "", nil, e
		}
	}
	for _, group := range [][]string{{"sports_cache", "sports_logos"}, {"spotify_private", "spotify_profile_epochs"}, {"media_devices", "media_credentials"}, {"recipes", "recipe_cache", "recipe_drafts", "recipe_shopping_batches"}} {
		present := 0
		for _, name := range group {
			if _, ok := tables[name]; ok {
				present++
			}
		}
		if present != 0 && present != len(group) {
			return "", "", nil, ErrSchema
		}
	}
	if _, notes := tables["notes"]; notes {
		if _, people := tables["people"]; !people {
			return "", "", nil, ErrSchema
		}
	}
	// Include exact DDL and ordered column metadata (including defaults), without
	// returning either. Reordering/mutating a schema therefore changes evidence.
	h := sha256.New()
	encoder := json.NewEncoder(h)
	if encoder.Encode(objects) != nil {
		return "", "", nil, ErrSchema
	}
	names := make([]string, 0, len(tables))
	for n := range tables {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if encoder.Encode(struct {
			Name    string
			Columns []column
		}{n, tables[n]}) != nil {
			return "", "", nil, ErrSchema
		}
	}
	return variant, hex.EncodeToString(h.Sum(nil)), tables, nil
}
