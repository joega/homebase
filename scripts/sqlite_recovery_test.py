"""Disposable SQLite recovery checks; no household database or runtime env reads."""

import contextlib
import hashlib
import importlib.util
import io
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).with_name("sqlite-recovery.py")
spec = importlib.util.spec_from_file_location("sqlite_recovery", SCRIPT)
recovery = importlib.util.module_from_spec(spec)
spec.loader.exec_module(recovery)


class SQLiteRecoveryTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.source = self.root / "PRIVATE source ?#.sqlite"
        self.backup = self.root / "backup.sqlite"
        self.restored = self.root / "restored.sqlite"
        self.connection = sqlite3.connect(str(self.source))
        self.addCleanup(self.connection.close)
        self.connection.executescript("""
          CREATE TABLE entries(id INTEGER PRIMARY KEY AUTOINCREMENT,title TEXT NOT NULL,photo BLOB);
          CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);
          INSERT INTO entries VALUES(71,'PRIVATE_TITLE',NULL),(72,'empty photo',X'');
        """)
        self.large = bytes(range(256)) * 1200
        self.connection.execute("INSERT INTO entries VALUES(99,'large photo',?)", (self.large,))
        self.connection.execute("INSERT INTO settings VALUES('PRIVATE_KEY',?)", (b"PRIVATE_TOKEN\x00\xff",))
        self.connection.commit()
        self.source.chmod(0o600)

    def run_script(self, operation, source=None, output=None, *extra):
        args = [operation, "--source", str(source or self.source), "--output", str(output or self.backup), *extra]
        result = subprocess.run([sys.executable, str(SCRIPT), *args], capture_output=True,
                                text=True, check=False, env={**os.environ, "PYTHONDONTWRITEBYTECODE": "1"})
        for private in (str(self.root), "PRIVATE_TITLE", "PRIVATE_KEY", "PRIVATE_TOKEN"):
            self.assertNotIn(private, result.stdout + result.stderr)
        return result

    def digest(self, path):
        return hashlib.sha256(path.read_bytes()).hexdigest()

    def check_database(self, path, count=3):
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        db = sqlite3.connect(path.as_uri() + "?mode=ro&immutable=1", uri=True)
        try:
            self.assertEqual(db.execute("PRAGMA integrity_check").fetchall(), [("ok",)])
            self.assertEqual(db.execute("PRAGMA journal_mode").fetchone(), ("delete",))
            self.assertEqual(db.execute("SELECT count(*) FROM entries").fetchone()[0], count)
            self.assertEqual(db.execute("SELECT photo FROM entries WHERE id=71").fetchone(), (None,))
            self.assertEqual(db.execute("SELECT photo FROM entries WHERE id=72").fetchone(), (b"",))
            self.assertEqual(db.execute("SELECT photo FROM entries WHERE id=99").fetchone(), (self.large,))
            self.assertEqual(db.execute("SELECT value,typeof(value) FROM settings WHERE key='PRIVATE_KEY'").fetchone(), (b"PRIVATE_TOKEN\x00\xff", "blob"))
        finally:
            db.close()
        for suffix in ("-wal", "-shm", "-journal"):
            self.assertFalse(Path(str(path) + suffix).exists())

    def test_online_backup_captures_committed_wal_and_fresh_restore_retains_next_id(self):
        self.connection.execute("PRAGMA journal_mode=WAL")
        self.connection.execute("PRAGMA wal_autocheckpoint=0")
        self.connection.execute("INSERT INTO entries VALUES(150,'only committed in WAL',X'0102')")
        self.connection.commit()
        main_only = self.root / "main-only.sqlite"
        main_only.write_bytes(self.source.read_bytes())
        db = sqlite3.connect(main_only.as_uri() + "?mode=ro&immutable=1", uri=True)
        try:
            self.assertEqual(db.execute("SELECT count(*) FROM entries").fetchone()[0], 3)
        finally:
            db.close()
        result = self.run_script("backup")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.check_database(self.backup, count=4)
        expected = self.digest(self.backup)
        result = self.run_script("restore", self.backup, self.restored, "--sha256", expected)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.digest(self.backup), expected)
        self.check_database(self.restored, count=4)
        restored = sqlite3.connect(str(self.restored))
        try:
            cursor = restored.execute("INSERT INTO entries(title) VALUES('next native write')")
            self.assertGreater(cursor.lastrowid, 150)
            restored.commit()
        finally:
            restored.close()

    def test_restore_requires_hash_and_fresh_output_and_preserves_existing_files(self):
        self.assertEqual(self.run_script("backup").returncode, 0)
        before = self.digest(self.backup)
        self.assertNotEqual(self.run_script("restore", self.backup, self.restored).returncode, 0)
        self.assertNotEqual(self.run_script("restore", self.backup, self.restored, "--sha256", "0" * 64).returncode, 0)
        self.assertFalse(self.restored.exists())
        self.assertEqual(self.run_script("restore", self.backup, self.restored, "--sha256", before).returncode, 0)
        restored = self.digest(self.restored)
        self.assertNotEqual(self.run_script("restore", self.backup, self.restored, "--sha256", before).returncode, 0)
        self.assertEqual(self.digest(self.restored), restored)
        self.assertEqual(self.digest(self.backup), before)

    def test_corrupt_restore_has_no_partial_output_and_all_diagnostics_are_fixed(self):
        corrupt = self.root / "corrupt.sqlite"
        corrupt.write_bytes(b"PRIVATE_NOT_SQLITE")
        corrupt.chmod(0o600)
        result = self.run_script("restore", corrupt, self.restored, "--sha256", self.digest(corrupt))
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(self.restored.exists())
        self.assertEqual(list(self.root.glob(".sqlite-recovery-*")), [])
        self.assertEqual(corrupt.read_bytes(), b"PRIVATE_NOT_SQLITE")

    def test_bounds_symlinks_private_permissions_and_nonregular_paths(self):
        self.assertNotEqual(self.run_script("backup", None, None, "--max-bytes", "1").returncode, 0)
        self.assertNotEqual(self.run_script("backup", None, None, "--timeout", "nan").returncode, 0)
        self.assertNotEqual(self.run_script("backup", None, None, "--timeout", "0.000000001").returncode, 0)
        self.assertFalse(self.backup.exists())
        link = self.root / "source-alias.sqlite"
        link.symlink_to(self.source)
        self.assertNotEqual(self.run_script("backup", link).returncode, 0)
        self.backup.symlink_to(self.source)
        self.assertNotEqual(self.run_script("backup").returncode, 0)
        self.backup.unlink()
        unsafe = self.root / "unsafe"
        unsafe.mkdir(mode=0o755)
        self.assertNotEqual(self.run_script("backup", None, unsafe / "new.sqlite").returncode, 0)
        fifo = self.root / "source-fifo"
        os.mkfifo(fifo, 0o600)
        self.assertNotEqual(self.run_script("backup", fifo).returncode, 0)

    def test_restore_rejects_backup_sidecars_and_unsafe_backup_permissions(self):
        self.assertEqual(self.run_script("backup").returncode, 0)
        expected = self.digest(self.backup)
        for suffix in ("-wal", "-shm", "-journal"):
            sidecar = Path(str(self.backup) + suffix)
            sidecar.write_bytes(b"PRIVATE_UNRECONCILED_SIDECAR")
            self.assertNotEqual(self.run_script("restore", self.backup, self.restored, "--sha256", expected).returncode, 0)
            sidecar.unlink()
        self.backup.chmod(0o644)
        self.assertNotEqual(self.run_script("restore", self.backup, self.restored, "--sha256", expected).returncode, 0)
        self.assertFalse(self.restored.exists())

    def test_destination_companions_are_refused_including_empty_and_dangling(self):
        self.assertEqual(self.run_script("backup").returncode, 0)
        expected = self.digest(self.backup)
        for suffix in ("-wal", "-shm", "-journal"):
            companion = Path(str(self.restored) + suffix)
            for contents in (b"", b"PRIVATE_STALE_COMPANION"):
                companion.write_bytes(contents)
                result = self.run_script("restore", self.backup, self.restored, "--sha256", expected)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(self.restored.exists())
                self.assertEqual(companion.read_bytes(), contents)
                companion.unlink()
            companion.symlink_to(self.root / "missing-private-file")
            self.assertNotEqual(self.run_script("restore", self.backup, self.restored, "--sha256", expected).returncode, 0)
            self.assertTrue(companion.is_symlink())
            self.assertFalse(self.restored.exists())
            companion.unlink()
        self.assertEqual(self.digest(self.backup), expected)

    def test_live_source_companions_and_hardlinked_databases_are_refused(self):
        for suffix in ("-wal", "-shm", "-journal"):
            companion = Path(str(self.source) + suffix)
            companion.symlink_to(self.root / "missing-private-companion")
            self.assertNotEqual(self.run_script("backup").returncode, 0)
            self.assertFalse(self.backup.exists())
            companion.unlink()
        alias = self.root / "source-hardlink"
        os.link(self.source, alias)
        self.assertNotEqual(self.run_script("backup").returncode, 0)
        self.assertFalse(self.backup.exists())

    def test_publication_and_changed_backup_fail_without_touching_original_or_target(self):
        self.assertEqual(self.run_script("backup").returncode, 0)
        expected = self.digest(self.backup)
        stderr = io.StringIO()
        with mock.patch.object(recovery.os, "link", side_effect=RuntimeError("PRIVATE_FAILURE")):
            with contextlib.redirect_stderr(stderr):
                code = recovery.main(["restore", "--source", str(self.backup), "--output", str(self.restored), "--sha256", expected])
        self.assertEqual(code, 1)
        self.assertNotIn("PRIVATE", stderr.getvalue())
        self.assertFalse(self.restored.exists())
        self.assertEqual(self.digest(self.backup), expected)
        self.assertEqual(list(self.root.glob(".sqlite-recovery-*")), [])
        original_check = recovery.unchanged_identity
        checks = 0

        def changed(path, stream, before, frozen=False):
            nonlocal checks
            checks += 1
            if checks == 2:
                replacement = self.root / "replacement.sqlite"
                replacement.write_bytes(path.read_bytes())
                replacement.chmod(0o600)
                os.replace(replacement, path)
            return original_check(path, stream, before, frozen)

        with mock.patch.object(recovery, "unchanged_identity", side_effect=changed):
            with contextlib.redirect_stderr(io.StringIO()):
                code = recovery.main(["restore", "--source", str(self.backup), "--output", str(self.restored), "--sha256", expected])
        self.assertEqual(code, 1)
        self.assertFalse(self.restored.exists())
        self.assertEqual(self.digest(self.backup), expected)


if __name__ == "__main__":
    unittest.main()
