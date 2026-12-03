package legacysnapshot

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Inspect accepts only a standalone, consistent SQLite snapshot supplied by
// the caller. It does not copy a live database or resolve outstanding WAL.
// Returned errors intentionally exclude driver details, paths, and row values.
func Inspect(ctx context.Context, path, sourceTimezone string) (Report, error) {
	return inspect(ctx, path, sourceTimezone, "", nil)
}

func inspect(ctx context.Context, path, sourceTimezone, expectedSHA string, read func(*sql.DB, Report) error) (report Report, err error) {
	if sourceTimezone == "" || sourceTimezone == "Local" || strings.TrimSpace(sourceTimezone) != sourceTimezone {
		return Report{}, ErrTimezone
	}
	if _, e := time.LoadLocation(sourceTimezone); e != nil {
		return Report{}, ErrTimezone
	}
	if e := ctx.Err(); e != nil {
		return Report{}, e
	}
	abs, info, e := regularPath(path)
	if e != nil {
		return Report{}, e
	}
	if e = checkSidecars(abs); e != nil {
		return Report{}, e
	}
	f, e := os.Open(abs)
	if e != nil {
		return Report{}, ErrRead
	}
	defer func() {
		if e := f.Close(); e != nil && err == nil {
			report, err = Report{}, ErrRead
		}
	}()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return Report{}, ErrChanged
	}
	before, e := hashFile(ctx, f, opened.Size())
	if e != nil {
		return Report{}, safeError(ctx, e)
	}
	// Verification also runs after unsupported/malformed input is rejected.
	defer func() {
		if e := verify(ctx, abs, f, opened, before); e != nil {
			report, err = Report{}, e
		}
		if err != nil {
			report = Report{}
		}
	}()
	if expectedSHA != "" && expectedSHA != before {
		return Report{}, ErrExpectedHash
	}
	u := url.URL{Scheme: "file", Path: abs}
	q := url.Values{"mode": {"ro"}, "immutable": {"1"}, "_pragma": {"query_only(1)"}}
	u.RawQuery = q.Encode()
	database, e := sql.Open("sqlite", u.String())
	if e != nil {
		return Report{}, safeError(ctx, ErrRead)
	}
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	defer func() {
		if e := database.Close(); e != nil && err == nil {
			report, err = Report{}, ErrRead
		}
	}()
	var queryOnly int
	if e = database.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); e != nil || queryOnly != 1 {
		return Report{}, safeError(ctx, ErrRead)
	}
	if e = integrity(ctx, database); e != nil {
		return Report{}, safeError(ctx, e)
	}
	variant, fingerprint, tables, e := inspectSchema(ctx, database)
	if e != nil {
		return Report{}, safeError(ctx, e)
	}
	report = Report{SnapshotSHA256: before, SchemaSHA256: fingerprint, Size: opened.Size(), SourceTimezone: sourceTimezone, Variant: variant, Tables: map[string]Table{}}
	for name := range core(VariantCurrent) {
		report.Tables[name] = Table{}
	}
	for name := range deferred() {
		report.Tables[name] = Table{}
	}
	for name, columns := range tables {
		if name == "sqlite_sequence" {
			continue
		}
		var count int64
		if e = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quote(name)).Scan(&count); e != nil {
			return Report{}, safeError(ctx, ErrRead)
		}
		evidence, e := blobEvidence(ctx, database, name, columns)
		if e != nil {
			return Report{}, safeError(ctx, e)
		}
		t := Table{Present: true, Rows: count, Blobs: evidence}
		for _, b := range evidence {
			if b.Bytes > math.MaxInt64-t.BlobBytes || b.Values > math.MaxInt64-t.BlobValues {
				return Report{}, ErrRead
			}
			t.BlobBytes += b.Bytes
			t.BlobValues += b.Values
		}
		h := sha256.New()
		if json.NewEncoder(h).Encode(evidence) != nil {
			return Report{}, ErrRead
		}
		t.BlobSHA256 = hex.EncodeToString(h.Sum(nil))
		report.Tables[name] = t
	}
	report.RetainedCredits = report.Tables["chore_history"].Rows
	if read != nil {
		if e = read(database, report); e != nil {
			return Report{}, safeError(ctx, e)
		}
	}
	return report, nil
}

func safeError(ctx context.Context, e error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return e
}

func regularPath(path string) (string, os.FileInfo, error) {
	if path == "" {
		return "", nil, ErrPath
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", nil, ErrPath
	}
	// Reject aliases through both final and ancestor symlinks, so verification
	// checks the same named file and its own sidecars.
	current := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(abs, current), string(filepath.Separator))
	var info os.FileInfo
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, e = os.Lstat(current)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", nil, ErrPath
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", nil, ErrPath
		}
	}
	if info == nil || !info.Mode().IsRegular() {
		return "", nil, ErrPath
	}
	return abs, info, nil
}
func checkSidecars(path string) error {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, e := os.Lstat(path + suffix)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil || !info.Mode().IsRegular() || info.Size() != 0 {
			return ErrSidecar
		}
	}
	return nil
}
func hashFile(ctx context.Context, f *os.File, size int64) (string, error) {
	h := sha256.New()
	reader := io.NewSectionReader(f, 0, size)
	buffer := make([]byte, 64*1024)
	var total int64
	for {
		if e := ctx.Err(); e != nil {
			return "", e
		}
		n, e := reader.Read(buffer)
		if n > 0 {
			h.Write(buffer[:n])
			total += int64(n)
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", ErrRead
		}
	}
	if total != size {
		return "", ErrChanged
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func verify(ctx context.Context, path string, f *os.File, before os.FileInfo, hash string) error {
	_, named, e := regularPath(path)
	if e != nil {
		return ErrChanged
	}
	current, e := f.Stat()
	if e != nil || !os.SameFile(before, named) || !os.SameFile(before, current) || before.Size() != named.Size() || before.Size() != current.Size() || !before.ModTime().Equal(named.ModTime()) || !before.ModTime().Equal(current.ModTime()) || before.Mode() != named.Mode() {
		return ErrChanged
	}
	if e = checkSidecars(path); e != nil {
		return e
	}
	after, e := hashFile(ctx, f, current.Size())
	if e != nil {
		return safeError(ctx, e)
	}
	if hash != after {
		return ErrChanged
	}
	return nil
}
func integrity(ctx context.Context, db *sql.DB) error {
	rows, e := db.QueryContext(ctx, "PRAGMA integrity_check")
	if e != nil {
		return ErrIntegrity
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var result string
		if rows.Scan(&result) != nil || result != "ok" {
			return ErrIntegrity
		}
		count++
	}
	if rows.Err() != nil || count != 1 {
		return ErrIntegrity
	}
	return nil
}

// Read BLOBs in fixed-size pieces, rather than allocating an entire private
// cache/photo value. SQLite rowid exists in every explicitly supported table.
func blobEvidence(ctx context.Context, db *sql.DB, table string, columns []column) ([]Blob, error) {
	names := make([]string, 0, len(columns))
	for _, c := range columns {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	out := []Blob{}
	for _, name := range names {
		var number int64
		if e := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+quote(table)+" WHERE typeof("+quote(name)+")='blob'").Scan(&number); e != nil {
			return nil, ErrRead
		}
		if number == 0 {
			continue
		}
		b := Blob{Column: name, Values: number}
		h := sha256.New()
		last := int64(math.MinInt64)
		op := ">="
		for {
			var id, size int64
			e := db.QueryRowContext(ctx, "SELECT rowid,length("+quote(name)+") FROM "+quote(table)+" WHERE typeof("+quote(name)+")='blob' AND rowid "+op+" ? ORDER BY rowid LIMIT 1", last).Scan(&id, &size)
			if e == sql.ErrNoRows {
				break
			}
			if e != nil || size < 0 || size > math.MaxInt64-b.Bytes {
				return nil, ErrRead
			}
			b.Bytes += size
			var frame [16]byte
			binary.BigEndian.PutUint64(frame[:8], uint64(id))
			binary.BigEndian.PutUint64(frame[8:], uint64(size))
			h.Write(frame[:])
			for offset := int64(0); offset < size; {
				length := min(int64(64*1024), size-offset)
				var chunk []byte
				if e = db.QueryRowContext(ctx, "SELECT substr("+quote(name)+",?,?) FROM "+quote(table)+" WHERE rowid=?", offset+1, length, id).Scan(&chunk); e != nil || int64(len(chunk)) != length {
					return nil, ErrRead
				}
				h.Write(chunk)
				offset += length
			}
			last, op = id, ">"
		}
		b.SHA256 = hex.EncodeToString(h.Sum(nil))
		out = append(out, b)
	}
	return out, nil
}
