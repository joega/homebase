//go:build integration

package integration_test

import (
	"app/internal/legacyfixture"
	"app/legacyimport"
	"app/legacysnapshot"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLegacyFrozenAcquisitionFeedsPinnedInspectorAndImportPlan(t *testing.T) {
	source := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	before := legacyfixture.Digest(t, source)
	output := filepath.Join(t.TempDir(), "private-acquisition")
	root, e := filepath.Abs("../..")
	checked(t, "resolve acquisition helper", e)
	command := exec.CommandContext(t.Context(), "python3", filepath.Join(root, "scripts", "legacy-snapshot.py"), "--source", source, "--source-frozen", "--output-dir", output)
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if e := command.Run(); e != nil {
		t.Fatal("synthetic frozen acquisition failed; private diagnostics withheld")
	}
	snapshot := filepath.Join(output, "snapshot.sqlite")
	report, e := legacysnapshot.Inspect(t.Context(), snapshot, "America/New_York")
	checked(t, "inspect acquired standalone snapshot", e)
	var receipt struct {
		Snapshot struct {
			SHA256 string `json:"sha256"`
		} `json:"snapshot"`
	}
	raw, e := os.ReadFile(filepath.Join(output, "receipt.json"))
	checked(t, "read synthetic private acquisition receipt", e)
	checked(t, "decode aggregate acquisition receipt", json.Unmarshal(raw, &receipt))
	if report.SnapshotSHA256 != receipt.Snapshot.SHA256 || report.Variant != legacysnapshot.VariantCurrent || before != legacyfixture.Digest(t, source) {
		t.Fatal("acquisition identity or original source preservation failed")
	}
	plan, e := legacyimport.Prepare(t.Context(), snapshot, legacyimport.Options{Namespace: "acquired-fixture", SnapshotSHA256: report.SnapshotSHA256, SourceTimezone: "America/New_York", HouseholdName: "Acquisition fixture"})
	checked(t, "prepare acquired private snapshot", e)
	if plan.Counts["calendar_events"] != 2 || plan.Counts["chore_credits"] != 2 || plan.Source.Tables["weather_cache"].Rows != 1 {
		t.Fatal("acquisition lost first-release or deferred inventory")
	}
}
