package legacyimport

import (
	"app/legacysnapshot"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func Prepare(ctx context.Context, path string, opts Options) (Plan, error) {
	data, report, e := legacysnapshot.Read(ctx, path, opts.SourceTimezone, opts.SnapshotSHA256)
	if e != nil {
		return Plan{}, e
	}
	return Build(data, report, opts)
}
func planDigest(p Plan) (string, error) {
	p.Digest = ""
	b, e := json.Marshal(p)
	if e != nil {
		return "", ErrValidation
	}
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:]), nil
}
func summary(p Plan) Summary {
	return Summary{SnapshotSHA256: p.Source.SnapshotSHA256, SchemaSHA256: p.Source.SchemaSHA256, PlanSHA256: p.Digest, Variant: p.Source.Variant, Counts: p.Counts, Warnings: p.Warnings}
}
