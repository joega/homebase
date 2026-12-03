"""Synthetic snapshot tests only; never open a real household source or .env."""

import argparse
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import sqlite3
import struct
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).with_name("legacy-snapshot.py")
spec = importlib.util.spec_from_file_location("legacy_snapshot", SCRIPT)
snapshot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(snapshot)


def raw_family(path):
    result = {}
    for suffix in ("", "-wal", "-shm", "-journal"):
        name = Path(str(path) + suffix)
        if name.exists() and name.is_file():
            info = name.stat()
            result[suffix] = (snapshot.identity(info), hashlib.sha256(name.read_bytes()).hexdigest())
    return result


class LegacySnapshotTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.source = self.root / "PRIVATE source ?# snapshot.sqlite"
        self.output = self.root / "new-private-output"
        self.connection = sqlite3.connect(str(self.source))
        self.connection.executescript("""
          CREATE TABLE people(id INTEGER PRIMARY KEY,name TEXT NOT NULL,photo BLOB);
          CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);
          CREATE TABLE PRIVATE_SCHEMA_TOKEN(id INTEGER PRIMARY KEY,body BLOB);
          INSERT INTO people VALUES(1,'PRIVATE_PERSON_NAME',NULL),(2,'Empty photo',X'');
          INSERT INTO settings VALUES('initialized','1');
        """)
        self.large = bytes(range(256)) * 1200
        self.connection.execute("INSERT INTO people VALUES(3,?,?)", ("Large photo", self.large))
        self.connection.execute("INSERT INTO settings VALUES(?,?)", ("PRIVATE_TOKEN_KEY", b"PRIVATE_SECRET\x00\xff"))
        self.connection.execute("INSERT INTO PRIVATE_SCHEMA_TOKEN VALUES(1,?)", (b"PRIVATE_DEFERRED_BODY",))
        self.connection.commit()
        self.connection.close()
        self.connection = None
        self.source.chmod(0o440)

    def args(self, **changes):
        values = {"source": str(self.source), "output_dir": str(self.output),
                  "source_frozen": True, "max_bytes": snapshot.DEFAULT_MAX_BYTES}
        values.update(changes)
        return argparse.Namespace(**values)

    def run_script(self, *extra, frozen=True, output=None):
        args = ["--source", str(self.source), "--output-dir", str(output or self.output)]
        if frozen:
            args.append("--source-frozen")
        result = subprocess.run([sys.executable, str(SCRIPT), *args, *extra],
                                text=True, capture_output=True, check=False,
                                env={**os.environ, "PYTHONDONTWRITEBYTECODE": "1"})
        for private in (str(self.root), "PRIVATE_PERSON_NAME", "PRIVATE_SECRET", "PRIVATE_SCHEMA_TOKEN"):
            self.assertNotIn(private, result.stdout + result.stderr)
        return result

    def check_snapshot(self, expected_people=3):
        standalone = self.output / "snapshot.sqlite"
        receipt_path = self.output / "receipt.json"
        self.assertEqual(self.output.stat().st_mode & 0o777, 0o700)
        self.assertEqual(standalone.stat().st_mode & 0o777, 0o600)
        self.assertEqual(receipt_path.stat().st_mode & 0o777, 0o600)
        self.assertEqual(set(path.name for path in self.output.iterdir()), {"snapshot.sqlite", "receipt.json"})
        receipt_text = receipt_path.read_text()
        for private in (str(self.root), "PRIVATE_PERSON_NAME", "PRIVATE_SECRET", "PRIVATE_SCHEMA_TOKEN", "PRIVATE_TOKEN_KEY"):
            self.assertNotIn(private, receipt_text)
        receipt = json.loads(receipt_text)
        self.assertEqual(receipt["snapshot"]["sha256"], hashlib.sha256(standalone.read_bytes()).hexdigest())
        self.assertEqual(receipt["source_freeze"], "operator-asserted-not-independently-verified")
        # Opening a frozen standalone snapshot read-only/immutable needs no
        # original WAL/SHM and creates no new output sidecars.
        db = sqlite3.connect(standalone.as_uri() + "?mode=ro&immutable=1", uri=True)
        try:
            self.assertEqual(db.execute("PRAGMA integrity_check").fetchall(), [("ok",)])
            self.assertEqual(db.execute("PRAGMA journal_mode").fetchone(), ("delete",))
            self.assertEqual(db.execute("SELECT count(*) FROM people").fetchone()[0], expected_people)
            self.assertEqual(db.execute("SELECT photo FROM people WHERE id=1").fetchone(), (None,))
            self.assertEqual(db.execute("SELECT photo FROM people WHERE id=2").fetchone(), (b"",))
            self.assertEqual(db.execute("SELECT photo FROM people WHERE id=3").fetchone(), (self.large,))
            self.assertEqual(db.execute("SELECT value,typeof(value) FROM settings WHERE key='PRIVATE_TOKEN_KEY'").fetchone(), (b"PRIVATE_SECRET\x00\xff", "blob"))
            self.assertEqual(db.execute("SELECT body FROM PRIVATE_SCHEMA_TOKEN").fetchone(), (b"PRIVATE_DEFERRED_BODY",))
        finally:
            db.close()
        for suffix in ("-wal", "-shm", "-journal"):
            self.assertFalse(Path(str(standalone) + suffix).exists())
        return receipt

    def test_standalone_preserves_all_bytes_without_opening_original_sqlite(self):
        before = raw_family(self.source)
        original_connect = sqlite3.connect
        calls = []

        def copied_only(path, *args, **kwargs):
            self.assertTrue(Path(path).is_relative_to(self.output))
            self.assertNotEqual(Path(path), self.source)
            calls.append(path)
            return original_connect(path, *args, **kwargs)

        with mock.patch.object(snapshot.sqlite3, "connect", side_effect=copied_only):
            snapshot.acquire(self.args())
        self.assertEqual(len(calls), 2)
        self.assertEqual(raw_family(self.source), before)
        receipt = self.check_snapshot()
        self.assertEqual(receipt["counts"], {"tables": 3, "rows": 6})

    def test_committed_rows_only_in_wal_are_captured_without_touching_shm(self):
        self.source.chmod(0o600)
        connection = sqlite3.connect(str(self.source))
        self.addCleanup(connection.close)
        self.assertEqual(connection.execute("PRAGMA journal_mode=WAL").fetchone(), ("wal",))
        connection.execute("PRAGMA wal_autocheckpoint=0")
        connection.execute("INSERT INTO people VALUES(4,'Only in WAL',X'1122')")
        connection.commit()
        self.assertGreater(Path(str(self.source) + "-wal").stat().st_size, 0)
        self.assertTrue(Path(str(self.source) + "-shm").exists())
        main_only = self.root / "main-file-only.sqlite"
        main_only.write_bytes(self.source.read_bytes())
        main_db = sqlite3.connect(main_only.as_uri() + "?mode=ro&immutable=1", uri=True)
        try:
            self.assertEqual(main_db.execute("SELECT count(*) FROM people").fetchone()[0], 3)
        finally:
            main_db.close()
        before = raw_family(self.source)
        result = self.run_script()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(raw_family(self.source), before)
        receipt = self.check_snapshot(expected_people=4)
        self.assertTrue(receipt["sources"]["wal"]["present"])
        self.assertTrue(receipt["sources"]["shm"]["present"])

    def test_hot_rollback_journal_recovers_only_owned_copy(self):
        self.source.chmod(0o600)
        child = r"""
import os, sqlite3, sys
db=sqlite3.connect(sys.argv[1])
db.execute('PRAGMA journal_mode=DELETE')
db.execute('PRAGMA synchronous=FULL')
db.execute('PRAGMA cache_size=1')
db.execute('BEGIN IMMEDIATE')
db.execute("UPDATE people SET photo=zeroblob(700000) WHERE id=3")
os._exit(0)
"""
        result = subprocess.run([sys.executable, "-c", child, str(self.source)],
                                capture_output=True, check=False)
        self.assertEqual(result.returncode, 0)
        journal = Path(str(self.source) + "-journal")
        self.assertGreater(journal.stat().st_size, 0)
        before = raw_family(self.source)
        result = self.run_script()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(raw_family(self.source), before)
        self.assertTrue(self.check_snapshot()["sources"]["journal"]["present"])

    def test_freeze_is_required_and_existing_outputs_are_never_overwritten(self):
        before = raw_family(self.source)
        self.assertNotEqual(self.run_script(frozen=False).returncode, 0)
        self.assertFalse(self.output.exists())
        self.output.mkdir(mode=0o700)
        sentinel = self.output / "keep"
        sentinel.write_bytes(b"PRIVATE_EXISTING_DESTINATION")
        self.assertNotEqual(self.run_script().returncode, 0)
        self.assertEqual(sentinel.read_bytes(), b"PRIVATE_EXISTING_DESTINATION")
        self.assertNotEqual(self.run_script(output=self.source).returncode, 0)
        self.assertEqual(raw_family(self.source), before)

    def test_symlink_and_nonregular_sources_sidecars_and_output_are_refused(self):
        before = raw_family(self.source)
        alias = self.root / "alias.sqlite"
        alias.symlink_to(self.source)
        with self.assertRaises(snapshot.SnapshotError):
            snapshot.acquire(self.args(source=str(alias)))
        parent_alias = self.root / "alias-directory"
        parent_alias.symlink_to(self.root, target_is_directory=True)
        with self.assertRaises(snapshot.SnapshotError):
            snapshot.acquire(self.args(source=str(parent_alias / self.source.name)))
        self.output.symlink_to(self.source)
        self.assertNotEqual(self.run_script().returncode, 0)
        self.output.unlink()
        wal = Path(str(self.source) + "-wal")
        wal.symlink_to(self.source)
        self.assertNotEqual(self.run_script().returncode, 0)
        wal.unlink()
        os.mkfifo(wal, 0o600)
        self.assertNotEqual(self.run_script().returncode, 0)
        wal.unlink()
        self.assertEqual(raw_family(self.source), before)
        self.assertFalse(self.output.exists())

    def test_conflicting_and_external_super_journals_are_refused(self):
        before = raw_family(self.source)
        wal = Path(str(self.source) + "-wal")
        journal = Path(str(self.source) + "-journal")
        wal.write_bytes(b"synthetic nonempty WAL")
        journal.write_bytes(b"synthetic nonempty journal")
        self.assertNotEqual(self.run_script().returncode, 0)
        wal.unlink()
        external = b"/PRIVATE_EXTERNAL_SUPER_JOURNAL"
        journal.write_bytes(b"synthetic journal" + external + struct.pack(">II", len(external), sum(external)) + snapshot.JOURNAL_MAGIC)
        self.assertNotEqual(self.run_script().returncode, 0)
        journal.unlink()
        self.assertEqual(raw_family(self.source), before)
        self.assertFalse(self.output.exists())

    def test_hardlinked_source_family_is_rejected_without_removing_original_links(self):
        wal = Path(str(self.source) + "-wal")
        os.link(self.source, wal)
        before = raw_family(self.source)
        self.assertNotEqual(self.run_script().returncode, 0)
        self.assertEqual(raw_family(self.source), before)
        self.assertTrue(wal.exists())
        self.assertFalse(self.output.exists())

    def test_changed_replaced_and_new_sidecar_sources_never_publish_receipt(self):
        self.source.chmod(0o600)
        original_bytes = self.source.read_bytes()
        for kind in ("content", "replacement", "new-sidecar"):
            with self.subTest(kind=kind):
                original = snapshot.copy_sources

                def changed(pinned, working):
                    original(pinned, working)
                    if kind == "content":
                        with self.source.open("r+b") as stream:
                            stream.seek(-1, os.SEEK_END)
                            old = stream.read(1)
                            stream.seek(-1, os.SEEK_END)
                            stream.write(bytes([old[0] ^ 1]))
                    elif kind == "replacement":
                        replacement = self.source.with_suffix(".replacement")
                        replacement.write_bytes(self.source.read_bytes())
                        os.replace(replacement, self.source)
                    else:
                        Path(str(self.source) + "-wal").write_bytes(b"PRIVATE_NEW_WAL")

                with mock.patch.object(snapshot, "copy_sources", side_effect=changed):
                    with self.assertRaises(snapshot.SnapshotError):
                        snapshot.acquire(self.args())
                self.assertFalse(self.output.exists())
                # Restore only our synthetic fixture for the next subcase.
                extra = Path(str(self.source) + "-wal")
                if extra.exists():
                    extra.unlink()
                self.source.write_bytes(original_bytes)

    def test_byte_limit_corruption_and_unexpected_errors_are_redacted_and_cleaned(self):
        before = raw_family(self.source)
        self.assertNotEqual(self.run_script("--max-bytes", "1").returncode, 0)
        self.assertNotEqual(self.run_script("--max-bytes", "0").returncode, 0)
        self.assertNotEqual(self.run_script("--PRIVATE_UNKNOWN", "PRIVATE_SECRET").returncode, 0)
        self.assertFalse(self.output.exists())

        with mock.patch.object(snapshot, "recover_copy", side_effect=RuntimeError("PRIVATE_SECRET traceback")):
            stderr = io.StringIO()
            with contextlib.redirect_stderr(stderr):
                code = snapshot.main(["--source", str(self.source), "--output-dir", str(self.output), "--source-frozen"])
            self.assertEqual(code, 1)
            self.assertNotIn("PRIVATE", stderr.getvalue())
            self.assertNotIn(str(self.root), stderr.getvalue())
        self.assertEqual(raw_family(self.source), before)
        self.assertFalse(self.output.exists())
        corrupt = self.root / "corrupt.sqlite"
        corrupt.write_bytes(b"PRIVATE_NOT_A_SQLITE_DATABASE")
        with self.assertRaises(sqlite3.Error):
            snapshot.acquire(self.args(source=str(corrupt)))
        self.assertEqual(corrupt.read_bytes(), b"PRIVATE_NOT_A_SQLITE_DATABASE")
        self.assertFalse(self.output.exists())

    def test_receipt_publication_failure_removes_only_owned_partial_artifacts(self):
        before = raw_family(self.source)
        original_link = os.link
        calls = 0

        def fail_receipt(*args, **kwargs):
            nonlocal calls
            calls += 1
            if calls == 2:
                raise OSError("PRIVATE_PUBLICATION_FAILURE")
            return original_link(*args, **kwargs)

        stderr = io.StringIO()
        with mock.patch.object(snapshot.os, "link", side_effect=fail_receipt):
            with contextlib.redirect_stderr(stderr):
                code = snapshot.main(["--source", str(self.source), "--output-dir", str(self.output), "--source-frozen"])
        self.assertEqual(code, 1)
        self.assertNotIn("PRIVATE", stderr.getvalue())
        self.assertEqual(raw_family(self.source), before)
        self.assertFalse(self.output.exists())



if __name__ == "__main__":
    unittest.main()
