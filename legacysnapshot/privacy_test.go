package legacysnapshot

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestUnsupportedSchemaIdentifiersNeverRevealPrivateStrings(t *testing.T) {
	const private = "FICTIONAL_PRIVATE_SCHEMA_IDENTIFIER"
	path := fixture(t, VariantBase)
	mutate(t, path, `CREATE TABLE "`+private+`"(value TEXT)`)
	before := digest(t, path)
	info, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	_, e = Inspect(context.Background(), path, "UTC")
	if !errors.Is(e, ErrSchema) || strings.Contains(e.Error(), private) {
		t.Fatal("unsupported schema identifier was not safely redacted")
	}
	unchanged(t, path, before, info)
	if e := schemaError("settings", private); strings.Contains(e.Error(), private) {
		t.Fatal("unsupported column identifier leaked")
	}
}
