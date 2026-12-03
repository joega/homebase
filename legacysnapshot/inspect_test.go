package legacysnapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// These fictional fixtures independently spell out Home HQ's source DDL from
// store.go, people.go, profiles.go, recurrence.go, shops.go and module stores.
// They never import or call dashboard.Open, including to build old schemas.
func fixture(t *testing.T, variant string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic ?immutable=0# snapshot.sqlite")
	writeFixture(t, path, variant)
	return path
}
func writeFixture(t *testing.T, path, variant string) {
	t.Helper()
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	defer database.Close()
	queries := []string{
		`CREATE TABLE entries(id INTEGER PRIMARY KEY,kind TEXT NOT NULL CHECK(kind IN ('event','chore','shopping')),title TEXT NOT NULL,owner TEXT NOT NULL DEFAULT 'Anyone',routine TEXT NOT NULL DEFAULT 'Morning',quantity TEXT NOT NULL DEFAULT '',date TEXT NOT NULL DEFAULT '',start TEXT NOT NULL DEFAULT '',end TEXT NOT NULL DEFAULT '',daily INTEGER NOT NULL DEFAULT 0,done INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE completions(entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,day TEXT NOT NULL,PRIMARY KEY(entry_id,day))`,
		`CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL)`,
		`INSERT INTO settings VALUES('initialized','1')`,
		`INSERT INTO entries(id,kind,title,daily,done) VALUES(1,'chore','FICTIONAL_PRIVATE_TITLE',1,1),(2,'event','Synthetic event',0,0),(3,'shopping','Synthetic item',0,0)`,
		`INSERT INTO completions VALUES(1,'2026-03-08')`,
	}
	if variant != VariantBase {
		queries = append(queries,
			`CREATE TABLE people(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL COLLATE NOCASE UNIQUE,active INTEGER NOT NULL DEFAULT 1,photo BLOB)`,
			`CREATE TABLE chore_history(id INTEGER PRIMARY KEY AUTOINCREMENT,entry_key TEXT NOT NULL,entry_id INTEGER NOT NULL,cycle TEXT NOT NULL,day TEXT NOT NULL,completed_at TEXT NOT NULL,person_id INTEGER REFERENCES people(id),person_name TEXT NOT NULL,title TEXT NOT NULL,UNIQUE(entry_key,cycle))`,
			`ALTER TABLE entries ADD COLUMN person_id INTEGER REFERENCES people(id)`,
			`ALTER TABLE entries ADD COLUMN entry_key TEXT NOT NULL DEFAULT ''`,
			`INSERT INTO settings VALUES('people_v1','1')`,
			`INSERT INTO people(id,name) VALUES(1,'FICTIONAL_PRIVATE_NAME')`,
			`UPDATE entries SET entry_key=printf('%032x',id)`,
			`INSERT INTO chore_history(entry_key,entry_id,cycle,day,completed_at,person_id,person_name,title) VALUES('00000000000000000000000000000001',1,'2026-03-07','2026-03-07','',NULL,'Legacy unknown','Synthetic retained chore'),('00000000000000000000000000000009',9,'once','2026-03-08','',1,'FICTIONAL_PRIVATE_NAME','Orphan credit')`,
		)
	}
	if variant == VariantCurrent {
		queries = append(queries,
			`ALTER TABLE people ADD COLUMN chore_eligible INTEGER NOT NULL DEFAULT 1 CHECK(chore_eligible IN (0,1))`,
			`CREATE TABLE person_preferences(person_id INTEGER PRIMARY KEY REFERENCES people(id),calendar_mode TEXT NOT NULL DEFAULT 'day')`,
			`CREATE TABLE entry_activity(id INTEGER PRIMARY KEY,entry_key TEXT NOT NULL,entry_id INTEGER NOT NULL,kind TEXT NOT NULL,action TEXT NOT NULL,actor_id INTEGER REFERENCES people(id),actor_name TEXT NOT NULL,title TEXT NOT NULL,occurred_at TEXT NOT NULL,cycle TEXT NOT NULL DEFAULT '')`,
			`ALTER TABLE entries ADD COLUMN created_by INTEGER REFERENCES people(id)`,
			`ALTER TABLE entries ADD COLUMN created_by_name TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN created_at TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN completed_by INTEGER REFERENCES people(id)`,
			`ALTER TABLE entries ADD COLUMN completed_by_name TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN completed_at TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE chore_history ADD COLUMN assigned_person_id INTEGER REFERENCES people(id)`,
			`ALTER TABLE chore_history ADD COLUMN assigned_person_name TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN repeat TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN repeat_every INTEGER NOT NULL DEFAULT 1`,
			`ALTER TABLE entries ADD COLUMN repeat_days INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE entries ADD COLUMN repeat_until TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN location TEXT NOT NULL DEFAULT ''`,
			`UPDATE entries SET repeat='daily' WHERE daily=1`,
			`CREATE TABLE shopping_stores(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL COLLATE NOCASE UNIQUE,active INTEGER NOT NULL DEFAULT 1)`,
			`ALTER TABLE entries ADD COLUMN shop_id INTEGER REFERENCES shopping_stores(id)`,
			`INSERT INTO settings VALUES('recurrence_v1','1'),('shopping_stores_v1','1')`,
			`INSERT INTO person_preferences VALUES(1,'week')`,
			`INSERT INTO entry_activity(entry_key,entry_id,kind,action,actor_name,title,occurred_at) VALUES('00000000000000000000000000000009',9,'chore','removed','','Synthetic orphan activity','')`,
		)
	}
	for _, query := range queries {
		if _, e = database.Exec(query); e != nil {
			t.Fatal("build synthetic fixture", e)
		}
	}
}
func mutate(t *testing.T, path string, queries ...string) {
	t.Helper()
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	defer database.Close()
	for _, query := range queries {
		if _, e = database.Exec(query); e != nil {
			t.Fatal("mutate synthetic fixture", e)
		}
	}
}
func digest(t *testing.T, path string) string {
	t.Helper()
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func unchanged(t *testing.T, path string, before string, info os.FileInfo) {
	t.Helper()
	after, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	if digest(t, path) != before || !os.SameFile(info, after) || info.Mode() != after.Mode() || !info.ModTime().Equal(after.ModTime()) {
		t.Fatal("inspection mutated source bytes, identity, mode or mtime")
	}
}

func TestInspectSupportedVariantsAreReadOnlyAndPreserveAbsentEvidence(t *testing.T) {
	for _, variant := range []string{VariantBase, VariantPeople, VariantCurrent} {
		t.Run(variant, func(t *testing.T) {
			path := fixture(t, variant)
			if e := os.Chmod(path, 0440); e != nil {
				t.Fatal(e)
			}
			before := digest(t, path)
			info, _ := os.Stat(path)
			got, e := Inspect(t.Context(), path, "America/New_York")
			if e != nil {
				t.Fatal(e)
			}
			if got.Variant != variant || got.SnapshotSHA256 != before || len(got.SchemaSHA256) != 64 || got.Size != info.Size() || got.SourceTimezone != "America/New_York" || got.Tables["entries"].Rows != 3 || !got.Tables["entries"].Present {
				t.Fatal("incorrect source evidence", got)
			}
			credits := int64(2)
			if variant == VariantBase {
				credits = 0
			}
			if got.RetainedCredits != credits || got.Tables["recipes"].Present || got.Tables["recipes"].Rows != 0 || got.Tables["people"].Present != (variant != VariantBase) {
				t.Fatal("missing modules or retained orphan credit misreported")
			}
			again, e := Inspect(t.Context(), path, "America/New_York")
			if e != nil || !reflect.DeepEqual(got, again) {
				t.Fatal("stable snapshot evidence is nondeterministic", e)
			}
			unchanged(t, path, before, info)
			for _, suffix := range []string{"-wal", "-journal", "-shm"} {
				if _, e = os.Stat(path + suffix); !errors.Is(e, os.ErrNotExist) {
					t.Fatal("inspection created SQLite sidecar", suffix)
				}
			}
			raw, _ := json.Marshal(got)
			for _, private := range []string{"FICTIONAL_PRIVATE_NAME", "FICTIONAL_PRIVATE_TITLE", "Legacy unknown"} {
				if bytes.Contains(raw, []byte(private)) {
					t.Fatal("report leaked source row text")
				}
			}
		})
	}
}

func addDeferred(t *testing.T, path string) {
	t.Helper()
	mutate(t, path,
		`CREATE TABLE weather_cache(location_key TEXT PRIMARY KEY,body TEXT NOT NULL)`,
		`CREATE TABLE sports_cache(team TEXT PRIMARY KEY,body BLOB NOT NULL)`,
		`CREATE TABLE sports_logos(team TEXT PRIMARY KEY,body BLOB NOT NULL)`,
		`CREATE TABLE spotify_private(key TEXT PRIMARY KEY,body BLOB NOT NULL)`,
		`CREATE TABLE spotify_profile_epochs(person_id INTEGER PRIMARY KEY,revision TEXT NOT NULL)`,
		`CREATE TABLE media_devices(id TEXT PRIMARY KEY,body BLOB NOT NULL)`,
		`CREATE TABLE media_credentials(id TEXT PRIMARY KEY REFERENCES media_devices(id) ON DELETE CASCADE,body BLOB NOT NULL)`,
		`CREATE TABLE notes(id INTEGER PRIMARY KEY AUTOINCREMENT,title TEXT NOT NULL,body TEXT NOT NULL,color TEXT NOT NULL CHECK(color IN ('butter','sage','peach','sky','lilac')),author_id INTEGER REFERENCES people(id) ON DELETE SET NULL,author_name TEXT NOT NULL DEFAULT '',recipient_id INTEGER REFERENCES people(id) ON DELETE SET NULL,recipient_name TEXT NOT NULL DEFAULT '',pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1)),archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),version INTEGER NOT NULL DEFAULT 1,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,archived_at TEXT NOT NULL DEFAULT '',create_key TEXT NOT NULL UNIQUE)`,
		`CREATE TABLE recipes(id INTEGER PRIMARY KEY AUTOINCREMENT,version INTEGER NOT NULL DEFAULT 1,title TEXT NOT NULL,body TEXT NOT NULL,provider_ref TEXT NOT NULL DEFAULT '',create_key TEXT NOT NULL DEFAULT '',photo BLOB,active INTEGER NOT NULL DEFAULT 1,favorite INTEGER NOT NULL DEFAULT 0,last_cooked TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE recipe_cache(key TEXT PRIMARY KEY,body BLOB NOT NULL,expires_at TEXT NOT NULL)`,
		`CREATE TABLE recipe_drafts(token TEXT PRIMARY KEY,owner TEXT NOT NULL,body TEXT NOT NULL,photo BLOB,created_at TEXT NOT NULL)`,
		`CREATE TABLE recipe_shopping_batches(token TEXT PRIMARY KEY,recipe_id INTEGER NOT NULL REFERENCES recipes(id),digest TEXT NOT NULL,added INTEGER NOT NULL,created_at TEXT NOT NULL)`,
		`INSERT INTO weather_cache VALUES('FICTIONAL_PRIVATE_LOCATION','FICTIONAL_PRIVATE_WEATHER')`,
		`INSERT INTO sports_cache VALUES('fictional-team',X'010203')`,
		`INSERT INTO sports_logos VALUES('fictional-team',X'0405')`,
		`INSERT INTO spotify_private VALUES('pending',X'06070809')`,
		`INSERT INTO spotify_profile_epochs VALUES(1,'FICTIONAL_PRIVATE_REVISION')`,
		`INSERT INTO media_devices VALUES('FICTIONAL_PRIVATE_DEVICE',X'1011')`,
		`INSERT INTO media_credentials VALUES('FICTIONAL_PRIVATE_DEVICE',X'121314')`,
		`INSERT INTO notes(title,body,color,created_at,updated_at,create_key) VALUES('FICTIONAL_PRIVATE_NOTE','FICTIONAL_PRIVATE_BODY','sage','','','FICTIONAL_PRIVATE_CREATE_KEY')`,
		`INSERT INTO recipes(id,title,body,photo) VALUES(1,'FICTIONAL_PRIVATE_RECIPE','{}',X'15161718')`,
		`INSERT INTO recipe_cache VALUES('FICTIONAL_PRIVATE_CACHE',X'202122','')`,
		`INSERT INTO recipe_drafts VALUES('FICTIONAL_PRIVATE_TOKEN','FICTIONAL_PRIVATE_OWNER','{}',X'2324','')`,
		`INSERT INTO recipe_shopping_batches VALUES('FICTIONAL_PRIVATE_BATCH',1,'FICTIONAL_PRIVATE_DIGEST',2,'')`,
	)
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	defer database.Close()
	photo := bytes.Repeat([]byte("SYNTHETIC_PRIVATE_PHOTO"), 10000)
	if _, e = database.Exec("UPDATE people SET photo=? WHERE id=1", photo); e != nil {
		t.Fatal(e)
	}
	if _, e = database.Exec("INSERT INTO settings VALUES('private-fixture',?)", []byte("SYNTHETIC_PRIVATE_SECRET")); e != nil {
		t.Fatal(e)
	}
}

func TestInspectInventoriesEveryDeferredModuleAndHashesAllBlobStorage(t *testing.T) {
	path := fixture(t, VariantCurrent)
	addDeferred(t, path)
	before := digest(t, path)
	info, _ := os.Stat(path)
	report, e := Inspect(t.Context(), path, "UTC")
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"notes", "recipes", "recipe_cache", "recipe_drafts", "recipe_shopping_batches", "weather_cache", "sports_cache", "sports_logos", "spotify_private", "spotify_profile_epochs", "media_devices", "media_credentials"} {
		table := report.Tables[name]
		if !table.Present || table.Rows != 1 {
			t.Fatal("deferred module was omitted", name)
		}
	}
	for name, want := range map[string]int64{"people": 230000, "recipes": 4, "recipe_cache": 3, "recipe_drafts": 2, "sports_cache": 3, "sports_logos": 2, "spotify_private": 4, "media_devices": 2, "media_credentials": 3, "settings": 24} {
		got := report.Tables[name]
		if got.BlobValues != 1 || got.BlobBytes != want || len(got.BlobSHA256) != 64 || len(got.Blobs) != 1 || len(got.Blobs[0].SHA256) != 64 {
			t.Fatal("incorrect BLOB preservation evidence", name, got)
		}
	}
	serialized, _ := json.Marshal(report)
	if bytes.Contains(serialized, []byte("PRIVATE")) || bytes.Contains(serialized, []byte("pending")) {
		t.Fatal("report dumped private keys or data")
	}
	unchanged(t, path, before, info)
	// A BLOB-only edit changes snapshot and BLOB evidence, while schema stays put.
	mutate(t, path, `UPDATE sports_logos SET body=X'0406'`)
	changed, e := Inspect(t.Context(), path, "UTC")
	if e != nil {
		t.Fatal(e)
	}
	if changed.SnapshotSHA256 == report.SnapshotSHA256 || changed.SchemaSHA256 != report.SchemaSHA256 || changed.Tables["sports_logos"].BlobSHA256 == report.Tables["sports_logos"].BlobSHA256 {
		t.Fatal("BLOB edit missing from evidence")
	}
}

func TestInspectRejectsPinnedUnsupportedAndPartialSchemasWithoutMutating(t *testing.T) {
	for _, test := range []struct {
		name, variant string
		queries       []string
	}{
		{"missing-marker", VariantCurrent, []string{`DELETE FROM settings WHERE key='recurrence_v1'`}},
		{"wrong-marker", VariantCurrent, []string{`UPDATE settings SET value='FICTIONAL_PRIVATE_MARKER' WHERE key='people_v1'`}},
		{"partial-profile", VariantPeople, []string{`ALTER TABLE entries ADD COLUMN created_at TEXT NOT NULL DEFAULT ''`}},
		{"partial-recurrence", VariantPeople, []string{`ALTER TABLE entries ADD COLUMN repeat TEXT NOT NULL DEFAULT ''`}},
		{"future-column", VariantCurrent, []string{`ALTER TABLE entries ADD COLUMN future_private TEXT DEFAULT 'FICTIONAL_PRIVATE_DEFAULT'`}},
		{"missing-core-table", VariantCurrent, []string{`DROP TABLE completions`}},
		{"wrong-primary-key", VariantBase, []string{`DROP TABLE completions`, `CREATE TABLE completions(entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,day TEXT NOT NULL,PRIMARY KEY(day,entry_id))`}},
		{"wrong-reference", VariantBase, []string{`DROP TABLE completions`, `CREATE TABLE completions(entry_id INTEGER NOT NULL REFERENCES entries(id),day TEXT NOT NULL,PRIMARY KEY(entry_id,day))`}},
		{"missing-unique", VariantPeople, []string{`ALTER TABLE people RENAME TO old_people`, `CREATE TABLE people(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL,active INTEGER NOT NULL DEFAULT 1,photo BLOB)`, `DROP TABLE old_people`}},
		{"partial-deferred-module", VariantCurrent, []string{`CREATE TABLE sports_cache(team TEXT PRIMARY KEY,body BLOB NOT NULL)`}},
		{"future-table", VariantCurrent, []string{`CREATE TABLE FICTIONAL_PRIVATE_UNKNOWN(secret TEXT)`}},
		{"view", VariantCurrent, []string{`CREATE VIEW FICTIONAL_PRIVATE_VIEW AS SELECT title FROM entries`}},
		{"trigger", VariantCurrent, []string{`CREATE TRIGGER FICTIONAL_PRIVATE_TRIGGER AFTER INSERT ON entries BEGIN INSERT INTO settings VALUES('private','FICTIONAL_PRIVATE_TRIGGER_BODY'); END`}},
		{"generated-column", VariantCurrent, []string{`ALTER TABLE entries ADD COLUMN future TEXT GENERATED ALWAYS AS (title) VIRTUAL`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := fixture(t, test.variant)
			mutate(t, path, test.queries...)
			before := digest(t, path)
			info, _ := os.Stat(path)
			report, e := Inspect(t.Context(), path, "UTC")
			if !errors.Is(e, ErrSchema) || !reflect.DeepEqual(report, Report{}) {
				t.Fatal("unsupported schema not rejected atomically", e)
			}
			if strings.Contains(e.Error(), "FICTIONAL_PRIVATE") {
				t.Fatal("schema error leaked private SQL or value")
			}
			unchanged(t, path, before, info)
		})
	}
}

func TestInspectRejectsUnsafePathsSidecarsTimezoneAndCorruption(t *testing.T) {
	path := fixture(t, VariantCurrent)
	before := digest(t, path)
	info, _ := os.Stat(path)
	for _, zone := range []string{"", "Local", "Not/A_Zone", " UTC"} {
		if _, e := Inspect(t.Context(), path, zone); !errors.Is(e, ErrTimezone) {
			t.Fatal("implicit/invalid zone accepted", zone, e)
		}
	}
	for _, suffix := range []string{"-wal", "-journal"} {
		if e := os.WriteFile(path+suffix, []byte("FICTIONAL_PRIVATE_SIDECAR"), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := Inspect(t.Context(), path, "UTC"); !errors.Is(e, ErrSidecar) {
			t.Fatal("nonempty sidecar ignored", suffix, e)
		}
		if e := os.Remove(path + suffix); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path+suffix, nil, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := Inspect(t.Context(), path, "UTC"); e != nil {
			t.Fatal("empty sidecar rejected", e)
		}
		if e := os.Remove(path + suffix); e != nil {
			t.Fatal(e)
		}
	}
	link := filepath.Join(t.TempDir(), "alias.sqlite")
	if e := os.Symlink(path, link); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(t.Context(), link, "UTC"); !errors.Is(e, ErrPath) {
		t.Fatal("symlink accepted", e)
	}
	ancestor := filepath.Join(t.TempDir(), "alias-directory")
	if e := os.Symlink(filepath.Dir(path), ancestor); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(t.Context(), filepath.Join(ancestor, filepath.Base(path)), "UTC"); !errors.Is(e, ErrPath) {
		t.Fatal("symlink ancestor accepted", e)
	}
	missing := filepath.Join(t.TempDir(), "absent.sqlite")
	if _, e := Inspect(t.Context(), missing, "UTC"); !errors.Is(e, ErrPath) {
		t.Fatal("missing snapshot accepted", e)
	}
	if _, e := os.Stat(missing); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("inspection created missing database")
	}
	if _, e := Inspect(t.Context(), t.TempDir(), "UTC"); !errors.Is(e, ErrPath) {
		t.Fatal("directory accepted", e)
	}
	unchanged(t, path, before, info)
	corrupt := filepath.Join(t.TempDir(), "corrupt.sqlite")
	if e := os.WriteFile(corrupt, []byte("FICTIONAL_PRIVATE_NOT_SQLITE"), 0600); e != nil {
		t.Fatal(e)
	}
	badBefore := digest(t, corrupt)
	badInfo, _ := os.Stat(corrupt)
	if _, e := Inspect(t.Context(), corrupt, "UTC"); e == nil || strings.Contains(e.Error(), "FICTIONAL_PRIVATE") {
		t.Fatal("corrupt file accepted/leaked", e)
	}
	unchanged(t, corrupt, badBefore, badInfo)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := Inspect(ctx, path, "UTC"); !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation ignored", e)
	}
}

func TestVerifyDetectsSameSizeEditsReplacementAndNewSidecars(t *testing.T) {
	for _, kind := range []string{"content", "replacement", "sidecar"} {
		t.Run(kind, func(t *testing.T) {
			path := fixture(t, VariantCurrent)
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			info, _ := f.Stat()
			hash, e := hashFile(t.Context(), f, info.Size())
			if e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "content":
				raw, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				raw[len(raw)-1] ^= 1
				if e = os.WriteFile(path, raw, 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Chtimes(path, info.ModTime(), info.ModTime()); e != nil {
					t.Fatal(e)
				}
			case "replacement":
				raw, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				replacement := path + ".replacement"
				if e = os.WriteFile(replacement, raw, 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Rename(replacement, path); e != nil {
					t.Fatal(e)
				}
			case "sidecar":
				if e = os.WriteFile(path+"-wal", []byte("synthetic WAL"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			e = verify(t.Context(), path, f, info, hash)
			if !errors.Is(e, ErrChanged) && !errors.Is(e, ErrSidecar) {
				t.Fatal("source change escaped verification", e)
			}
		})
	}
}

func TestInspectRejectsRealWALWithoutCheckpointingOrRemovingPrivatePendingRows(t *testing.T) {
	path := fixture(t, VariantCurrent)
	addDeferred(t, path)
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	defer database.Close()
	if _, e = database.Exec("PRAGMA journal_mode=WAL"); e != nil {
		t.Fatal(e)
	}
	if _, e = database.Exec("INSERT INTO settings VALUES('synthetic-wal-change','FICTIONAL_PRIVATE_WAL')"); e != nil {
		t.Fatal(e)
	}
	wal, e := os.Stat(path + "-wal")
	if e != nil || wal.Size() == 0 {
		t.Fatal("fixture did not retain live WAL", e)
	}
	before, walBefore := digest(t, path), digest(t, path+"-wal")
	info, _ := os.Stat(path)
	if _, e = Inspect(t.Context(), path, "UTC"); !errors.Is(e, ErrSidecar) {
		t.Fatal("live WAL snapshot was accepted", e)
	}
	unchanged(t, path, before, info)
	if digest(t, path+"-wal") != walBefore {
		t.Fatal("inspection checkpointed or changed WAL")
	}
	var pending int
	if e = database.QueryRow("SELECT count(*) FROM spotify_private WHERE key='pending'").Scan(&pending); e != nil || pending != 1 {
		t.Fatal("inspection ran legacy startup's pending deletion", e)
	}
}

func TestBlobEvidenceDistinguishesNullAndEmptyWithoutReturningRowKeys(t *testing.T) {
	path := fixture(t, VariantCurrent)
	mutate(t, path, `UPDATE people SET photo=X'000102' WHERE id=1`, `INSERT INTO people(id,name,photo) VALUES(2,'Synthetic empty photo',X''),(3,'Synthetic missing photo',NULL)`)
	report, e := Inspect(t.Context(), path, "UTC")
	if e != nil {
		t.Fatal(e)
	}
	got := report.Tables["people"]
	if got.BlobValues != 2 || got.BlobBytes != 3 || len(got.Blobs) != 1 || len(got.Blobs[0].SHA256) != 64 {
		t.Fatal("empty BLOB collapsed into NULL", got)
	}
	before := got.Blobs[0].SHA256
	mutate(t, path, `UPDATE people SET photo=NULL WHERE id=2`)
	changed, e := Inspect(t.Context(), path, "UTC")
	if e != nil {
		t.Fatal(e)
	}
	if changed.Tables["people"].BlobValues != 1 || changed.Tables["people"].Blobs[0].SHA256 == before {
		t.Fatal("empty-versus-absent BLOB missing from evidence")
	}
}

func TestSchemaFingerprintTracksDDLAndIntegrityChecksAllPages(t *testing.T) {
	path := fixture(t, VariantCurrent)
	first, e := Inspect(t.Context(), path, "UTC")
	if e != nil {
		t.Fatal(e)
	}
	mutate(t, path, `CREATE INDEX entries_kind_date ON entries(kind,date)`)
	second, e := Inspect(t.Context(), path, "UTC")
	if e != nil || second.SchemaSHA256 == first.SchemaSHA256 {
		t.Fatal("schema fingerprint ignored DDL", e)
	}
	// Corrupt a btree page while preserving the SQLite header.
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for i := 4096; i < min(4128, len(raw)); i++ {
		raw[i] = 0xff
	}
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	before := digest(t, path)
	info, _ := os.Stat(path)
	if _, e = Inspect(t.Context(), path, "UTC"); e == nil {
		t.Fatal("damaged btree escaped integrity check")
	}
	unchanged(t, path, before, info)
}
