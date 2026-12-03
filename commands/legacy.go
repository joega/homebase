package commands

import (
	"app/legacyimport"
	"app/legacysnapshot"
	"context"
	"encoding/json"
	"flag"
	"go.laravel.com/console"
)

// LegacyInspect never calls legacy application startup or writes a target.
type LegacyInspect struct{ source, timezone string }

func (*LegacyInspect) Name() string { return "homebase:legacy-inspect" }
func (*LegacyInspect) Description() string {
	return "Inspect a consistent private legacy snapshot read-only (counts/hashes only)"
}
func (c *LegacyInspect) Flags(f *flag.FlagSet) {
	f.StringVar(&c.source, "source", "", "Standalone consistent SQLite snapshot path")
	f.StringVar(&c.timezone, "timezone", "", "Explicit source IANA timezone")
}
func (c *LegacyInspect) Run(ctx context.Context, out *console.Console) error {
	r, e := legacysnapshot.Inspect(ctx, c.source, c.timezone)
	if e != nil {
		return e
	}
	b, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return legacysnapshot.ErrRead
	}
	out.Line(string(b))
	return nil
}

type LegacyImport struct {
	source  string
	options legacyimport.Options
	apply   bool
}

func (*LegacyImport) Name() string { return "homebase:legacy-import" }
func (*LegacyImport) Description() string {
	return "Dry-run a private legacy import; --apply writes only an empty target"
}
func (c *LegacyImport) Flags(f *flag.FlagSet) {
	f.StringVar(&c.source, "source", "", "Standalone consistent SQLite snapshot path")
	f.StringVar(&c.options.SourceTimezone, "timezone", "", "Explicit source IANA timezone")
	f.StringVar(&c.options.SnapshotSHA256, "sha256", "", "Expected immutable snapshot SHA-256")
	f.StringVar(&c.options.Namespace, "namespace", "", "Stable source namespace for replay protection")
	f.StringVar(&c.options.HouseholdName, "household", "", "Reviewed target household name")
	f.BoolVar(&c.apply, "apply", false, "Apply the verified import atomically to an empty household target")
}
func (c *LegacyImport) Run(ctx context.Context, out *console.Console) error {
	var s legacyimport.Summary
	var e error
	mode := "dry_run"
	if c.apply {
		mode = "apply"
		s, e = legacyimport.Apply(ctx, c.source, c.options)
	} else {
		var p legacyimport.Plan
		p, e = legacyimport.Prepare(ctx, c.source, c.options)
		if e == nil {
			s, e = legacyimport.CheckTarget(ctx, p)
		}
	}
	if e != nil {
		return e
	}
	b, e := json.MarshalIndent(struct {
		Mode   string
		Result legacyimport.Summary
	}{mode, s}, "", "  ")
	if e != nil {
		return legacyimport.ErrTarget
	}
	out.Line(string(b))
	return nil
}

type LegacyVerify struct {
	source  string
	options legacyimport.Options
}

func (*LegacyVerify) Name() string { return "homebase:legacy-verify" }
func (*LegacyVerify) Description() string {
	return "Reconcile first-release records with the imported snapshot without repairing target writes"
}
func (c *LegacyVerify) Flags(f *flag.FlagSet) {
	f.StringVar(&c.source, "source", "", "Standalone consistent SQLite snapshot path")
	f.StringVar(&c.options.SourceTimezone, "timezone", "", "Explicit source IANA timezone")
	f.StringVar(&c.options.SnapshotSHA256, "sha256", "", "Expected immutable snapshot SHA-256")
	f.StringVar(&c.options.Namespace, "namespace", "", "Stable imported source namespace")
	f.StringVar(&c.options.HouseholdName, "household", "", "Reviewed original target household name")
}
func (c *LegacyVerify) Run(ctx context.Context, out *console.Console) error {
	r, e := legacyimport.Verify(ctx, c.source, c.options)
	if e != nil {
		return e
	}
	b, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return legacyimport.ErrTarget
	}
	out.Line(string(b))
	if !r.Matches {
		return legacyimport.ErrReconcile
	}
	return nil
}
