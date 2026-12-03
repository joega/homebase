// Package legacyfixture builds strictly synthetic Home HQ snapshots for tests.
// It never imports the legacy application or opens any household runtime file.
package legacyfixture

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"app/legacysnapshot"
	_ "modernc.org/sqlite"
)

const (
	CreatorID         int64 = 101
	ArchivedID        int64 = 205
	ExcludedID        int64 = 309
	EventID           int64 = 410
	AllDayID          int64 = 411
	OnceID            int64 = 510
	RecurringID       int64 = 511
	ReusedID          int64 = 512
	PickedID          int64 = 610
	PendingID         int64 = 611
	UnknownPickedID   int64 = 612
	ArchivedStoreID   int64 = 710
	ActiveStoreID     int64 = 711
	CreditID          int64 = 810
	OrphanCreditID    int64 = 811
	UnknownActivityID int64 = 910
	KnownActivityID   int64 = 911
	PrivateMarker           = "FICTIONAL_PRIVATE_IMPORT_MARKER"
	TextKey                 = "fictional-private-text"
	TextValue               = "FICTIONAL_PRIVATE_TEXT_VALUE"
	BlobKey                 = "fictional-private-blob"
	EmptyTextKey            = "fictional-empty-text"
	EmptyBlobKey            = "fictional-empty-blob"
)

var PhotoBytes = []byte{0, 1, 2, 127, 128, 255}
var SettingBytes = []byte{0, 255, 1, 2, 3, 4, 5}

func Key(id int64) string { return fmt.Sprintf("%032x", id) }
func OrphanKey() string   { return Key(9001) }
func checked(t testing.TB, operation string, e error) {
	t.Helper()
	if e != nil {
		t.Fatalf("%s failed (%T); source SQL and values withheld", operation, e)
	}
}
func open(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	checked(t, "open synthetic snapshot", e)
	return db
}
func Mutate(t testing.TB, path string, queries ...string) {
	t.Helper()
	db := open(t, path)
	defer db.Close()
	for _, q := range queries {
		_, e := db.Exec(q)
		checked(t, "mutate synthetic snapshot", e)
	}
}
func Digest(t testing.TB, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	checked(t, "read synthetic snapshot hash", e)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// New independently spells the supported source DDL. Numeric IDs are deliberately
// high, and an orphan credit reuses a live numeric ID under a different key.
func New(t testing.TB, variant string) string {
	t.Helper()
	if variant != legacysnapshot.VariantBase && variant != legacysnapshot.VariantPeople && variant != legacysnapshot.VariantCurrent {
		t.Fatal("unsupported synthetic fixture variant")
	}
	path := filepath.Join(t.TempDir(), "synthetic ?immutable=0# household.sqlite")
	queries := []string{
		`CREATE TABLE entries(id INTEGER PRIMARY KEY,kind TEXT NOT NULL CHECK(kind IN ('event','chore','shopping')),title TEXT NOT NULL,owner TEXT NOT NULL DEFAULT 'Anyone',routine TEXT NOT NULL DEFAULT 'Morning',quantity TEXT NOT NULL DEFAULT '',date TEXT NOT NULL DEFAULT '',start TEXT NOT NULL DEFAULT '',end TEXT NOT NULL DEFAULT '',daily INTEGER NOT NULL DEFAULT 0,done INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE completions(entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,day TEXT NOT NULL,PRIMARY KEY(entry_id,day))`,
		`CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL)`,
		`INSERT INTO settings VALUES('initialized','1'),('fictional-private-text','FICTIONAL_PRIVATE_TEXT_VALUE'),('fictional-private-blob',X'00ff0102030405'),('fictional-empty-text',''),('fictional-empty-blob',X''),('weather_location','FICTIONAL_PRIVATE_IMPORT_MARKER'),('sports_favorites','fictional-bundled-legacy-slugs')`,
		`INSERT INTO entries(id,kind,title,date,start) VALUES(410,'event','Fictional month-end appointment','2026-01-31','10:00'),(411,'event','Fictional all-day plan','2026-12-02','')`,
		`INSERT INTO entries(id,kind,title,routine,daily,done) VALUES(510,'chore','Fictional unknown one-time completion','Morning',0,1),(511,'chore','Fictional recurring routine','Evening',1,1),(512,'chore','Fictional reused numeric ID replacement','Afternoon',0,0)`,
		`INSERT INTO entries(id,kind,title,quantity,done) VALUES(610,'shopping','Fictional milk','2 large cartons',1),(611,'shopping','Fictional oats','one resealable family-size bag',0),(612,'shopping','Fictional unknown pickup','4',1)`,
		`INSERT INTO completions VALUES(511,'2026-03-07'),(511,'2026-03-08')`,
	}
	if variant != legacysnapshot.VariantBase {
		queries = append(queries,
			`CREATE TABLE people(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL COLLATE NOCASE UNIQUE,active INTEGER NOT NULL DEFAULT 1,photo BLOB)`,
			`CREATE TABLE chore_history(id INTEGER PRIMARY KEY AUTOINCREMENT,entry_key TEXT NOT NULL,entry_id INTEGER NOT NULL,cycle TEXT NOT NULL,day TEXT NOT NULL,completed_at TEXT NOT NULL,person_id INTEGER REFERENCES people(id),person_name TEXT NOT NULL,title TEXT NOT NULL,UNIQUE(entry_key,cycle))`,
			`ALTER TABLE entries ADD COLUMN person_id INTEGER REFERENCES people(id)`,
			`ALTER TABLE entries ADD COLUMN entry_key TEXT NOT NULL DEFAULT ''`,
			`INSERT INTO settings VALUES('people_v1','1')`,
			`INSERT INTO people(id,name,active,photo) VALUES(101,'Fictional Creator Profile',1,NULL),(205,'Fictional Picker Profile',0,X''),(309,'Fictional Excluded Profile',1,X'0001027f80ff')`,
			`UPDATE entries SET entry_key=printf('%032x',id)`,
			`UPDATE entries SET person_id=101 WHERE id IN (410,511)`,
			`UPDATE entries SET person_id=205 WHERE id=411`,
			`UPDATE entries SET person_id=309 WHERE id=512`,
			`INSERT INTO chore_history(id,entry_key,entry_id,cycle,day,completed_at,person_id,person_name,title) VALUES(810,'000000000000000000000000000001ff',511,'2026-03-07','2026-03-07','2026-03-08T04:30:00Z',205,'Historical picker snapshot','Historical routine title'),(811,'00000000000000000000000000002329',512,'once','2026-03-06','',NULL,'','Fictional removed orphan credit')`,
		)
	}
	if variant == legacysnapshot.VariantCurrent {
		queries = append(queries,
			`ALTER TABLE people ADD COLUMN chore_eligible INTEGER NOT NULL DEFAULT 1 CHECK(chore_eligible IN (0,1))`,
			`UPDATE people SET chore_eligible=0 WHERE id=309`,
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
			`UPDATE chore_history SET assigned_person_id=309,assigned_person_name='Historical assignee snapshot' WHERE id=810`,
			`ALTER TABLE entries ADD COLUMN repeat TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN repeat_every INTEGER NOT NULL DEFAULT 1`,
			`ALTER TABLE entries ADD COLUMN repeat_days INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE entries ADD COLUMN repeat_until TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE entries ADD COLUMN location TEXT NOT NULL DEFAULT ''`,
			`UPDATE entries SET repeat='monthly',location='Fictional community room' WHERE id=410`,
			`UPDATE entries SET repeat='daily',date='2026-03-01',repeat_until='2026-12-31' WHERE id=511`,
			`UPDATE entries SET created_by=101,created_by_name='Original creator snapshot',created_at='2026-01-01T14:00:00Z' WHERE id IN(410,511,610)`,
			`UPDATE entries SET completed_by=205,completed_by_name='Actual picker snapshot',completed_at='2026-12-02T13:10:00Z' WHERE id=610`,
			`UPDATE entries SET completed_by=101,completed_by_name='Last entry completer must not fill cycles',completed_at='2026-03-09T03:00:00Z' WHERE id=511`,
			`CREATE TABLE shopping_stores(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL COLLATE NOCASE UNIQUE,active INTEGER NOT NULL DEFAULT 1)`,
			`ALTER TABLE entries ADD COLUMN shop_id INTEGER REFERENCES shopping_stores(id)`,
			`INSERT INTO settings VALUES('recurrence_v1','1'),('shopping_stores_v1','1')`,
			`INSERT INTO shopping_stores(id,name,active) VALUES(710,'Fictional archived market',0),(711,'Fictional active hardware',1)`,
			`UPDATE entries SET shop_id=710 WHERE id=610`,
			`UPDATE entries SET shop_id=711 WHERE id=611`,
			`INSERT INTO person_preferences VALUES(101,'week'),(205,'month'),(309,'3day')`,
			`INSERT INTO entry_activity(id,entry_key,entry_id,kind,action,actor_id,actor_name,title,occurred_at,cycle) VALUES(910,'00000000000000000000000000002329',512,'chore','removed',NULL,'','Fictional orphan unknown activity','','once'),(911,'00000000000000000000000000000262',610,'shopping','completed',205,'Actual picker snapshot','Fictional milk','2026-12-02T13:10:00Z','')`,
		)
	}
	Mutate(t, path, queries...)
	if variant == legacysnapshot.VariantCurrent {
		addDeferred(t, path)
	}
	return path
}
func addDeferred(t testing.TB, path string) {
	t.Helper()
	Mutate(t, path,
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
		`INSERT INTO weather_cache VALUES('fictional-location','FICTIONAL_PRIVATE_IMPORT_MARKER')`,
		`INSERT INTO sports_cache VALUES('fictional-team',X'010203')`,
		`INSERT INTO sports_logos VALUES('fictional-team',X'0405')`,
		`INSERT INTO spotify_private VALUES('pending',X'06070809')`,
		`INSERT INTO spotify_profile_epochs VALUES(101,'FICTIONAL_PRIVATE_IMPORT_MARKER')`,
		`INSERT INTO media_devices VALUES('fictional-private-device',X'1011')`,
		`INSERT INTO media_credentials VALUES('fictional-private-device',X'121314')`,
		`INSERT INTO notes(title,body,color,created_at,updated_at,create_key) VALUES('Fictional private note','FICTIONAL_PRIVATE_IMPORT_MARKER','sage','','','fictional-note-create')`,
		`INSERT INTO recipes(id,title,body,photo) VALUES(1,'Fictional recipe','{}',X'15161718')`,
		`INSERT INTO recipe_cache VALUES('fictional-cache',X'202122','')`,
		`INSERT INTO recipe_drafts VALUES('fictional-token','fictional-owner','{}',X'2324','')`,
		`INSERT INTO recipe_shopping_batches VALUES('fictional-batch',1,'fictional-digest',2,'')`,
	)
}
