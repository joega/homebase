"""Synthetic-only regression checks; no runtime environment or database access."""

import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).with_name("recovery-manifest.py")
spec = importlib.util.spec_from_file_location("recovery_manifest", SCRIPT)
manifest = importlib.util.module_from_spec(spec)
spec.loader.exec_module(manifest)


class RecoveryManifestTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.dump = self.root / "fictional.sqlite"
        self.binary = self.root / "fictional-binary"
        self.environment = self.root / "fictional-protected-environment"
        self.output = self.root / "manifest.json"
        self.dump.write_bytes(b"SQLite format 3 fictional backup bytes")
        self.binary.write_bytes(b"fictional application binary")
        self.environment.write_bytes(b"APP_KEY=fictional-only-do-not-print\n")
        self.dump.chmod(0o600)
        self.binary.chmod(0o755)
        self.environment.chmod(0o600)
        self.args = ["--dump", str(self.dump), "--binary", str(self.binary), "--output", str(self.output)]

    def run_script(self, *extra, args=None):
        result = subprocess.run([sys.executable, str(SCRIPT), *(args or self.args), *extra],
                                capture_output=True, text=True, check=False)
        self.assertNotIn(str(self.root), result.stdout + result.stderr)
        self.assertNotIn("fictional-only-do-not-print", result.stdout + result.stderr)
        return result

    def test_private_manifest_contains_identity_without_paths_or_contents(self):
        result = self.run_script("--environment-backup", str(self.environment), "--for-restore",
                                 "--schema-identity", "2026_12_02_000008_create_legacy_import",
                                 "--image-digest", "sha256:" + "a" * 64)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "Recovery manifest created.\n")
        self.assertEqual(self.output.stat().st_mode & 0o777, 0o600)
        raw = self.output.read_text()
        data = json.loads(raw)
        self.assertNotIn(str(self.root), raw)
        self.assertNotIn("APP_KEY", raw)
        self.assertEqual(data["dump"]["sha256"], hashlib.sha256(self.dump.read_bytes()).hexdigest())
        self.assertEqual(data["binary"]["sha256"], hashlib.sha256(self.binary.read_bytes()).hexdigest())
        self.assertEqual(data["environment_backup"]["sha256"], hashlib.sha256(self.environment.read_bytes()).hexdigest())
        self.assertEqual(data["manifest_version"], 1)

    def test_preparation_explicitly_marks_missing_environment(self):
        self.assertEqual(self.run_script().returncode, 0)
        data = json.loads(self.output.read_text())
        self.assertEqual(data["readiness"], "preparation-only")
        self.assertEqual(data["environment_backup"]["state"], "missing-not-restore-ready")

    def test_real_restore_needs_environment_and_schema(self):
        self.assertNotEqual(self.run_script("--for-restore").returncode, 0)
        self.assertNotEqual(self.run_script("--for-restore", "--environment-backup", str(self.environment)).returncode, 0)
        self.assertFalse(self.output.exists())

    def test_explicit_overwrite_and_hardlink_input_protection(self):
        self.assertEqual(self.run_script().returncode, 0)
        original = self.output.read_bytes()
        self.assertNotEqual(self.run_script().returncode, 0)
        self.assertEqual(original, self.output.read_bytes())
        self.assertEqual(self.run_script("--overwrite").returncode, 0)
        self.output.unlink()
        os.link(self.dump, self.output)
        self.assertNotEqual(self.run_script("--overwrite").returncode, 0)
        self.assertEqual(self.dump.read_bytes(), b"SQLite format 3 fictional backup bytes")

    def test_same_input_output_and_symlinks_are_refused(self):
        args = ["--dump", str(self.dump), "--binary", str(self.binary), "--output", str(self.dump)]
        self.assertNotEqual(self.run_script("--overwrite", args=args).returncode, 0)
        link = self.root / "linked-dump"
        link.symlink_to(self.dump)
        args = ["--dump", str(link), "--binary", str(self.binary), "--output", str(self.output)]
        self.assertNotEqual(self.run_script(args=args).returncode, 0)
        parent_link = self.root / "linked-directory"
        parent_link.symlink_to(self.root, target_is_directory=True)
        args = ["--dump", str(parent_link / self.dump.name), "--binary", str(self.binary), "--output", str(self.output)]
        self.assertNotEqual(self.run_script(args=args).returncode, 0)
        self.output.symlink_to(self.dump)
        self.assertNotEqual(self.run_script("--overwrite").returncode, 0)

    def test_unsafe_modes_and_nonregular_artifacts_are_refused(self):
        for target, mode in [(self.dump, 0o644), (self.dump, 0o4600), (self.environment, 0o640), (self.binary, 0o777), (self.binary, 0o4755)]:
            with self.subTest(mode=mode):
                original = target.stat().st_mode & 0o777
                target.chmod(mode)
                extra = ("--environment-backup", str(self.environment)) if target == self.environment else ()
                self.assertNotEqual(self.run_script(*extra).returncode, 0)
                target.chmod(original)
        self.root.chmod(0o755)
        self.assertNotEqual(self.run_script().returncode, 0)
        self.root.chmod(0o700)
        self.dump.unlink()
        self.dump.mkdir()
        self.assertNotEqual(self.run_script().returncode, 0)
        self.dump.rmdir()
        os.mkfifo(self.dump, 0o600)
        self.assertNotEqual(self.run_script().returncode, 0)

    def test_immutable_identity_fields_refuse_urls_or_paths(self):
        self.assertNotEqual(self.run_script("--image-digest", "https://private.invalid/secret").returncode, 0)
        self.assertNotEqual(self.run_script("--image-digest", "https://private.invalid/secret@sha256:" + "a" * 64).returncode, 0)
        self.assertNotEqual(self.run_script("--schema-identity", "/private/schema").returncode, 0)
        self.assertNotEqual(self.run_script("--unknown-private-argument", str(self.environment)).returncode, 0)


if __name__ == "__main__":
    unittest.main()
