"""Faked Docker only: these tests never build, start or delete containers."""

import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("pilot", Path(__file__).with_name("pilot.py"))
pilot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pilot)


class FakeDocker:
    def __init__(self):
        self.calls = []
        self.started = False
        self.image = False
        self.foreign = False
        self.project_exists = False
        self.bad_port = False
        self.failed_migration = False
        self.unlabeled_named_resource = False
        self.foreign_image = False
        self.daemon_denied = False
        self.build_failed = False

    def labels(self, docker, service=None):
        labels = {"com.docker.compose.project": docker.state["project"], "io.homebase.pilot": "true",
                  "io.homebase.pilot.project": docker.state["project"], "io.homebase.pilot.token": docker.state["token"]}
        if service:
            labels["com.docker.compose.service"] = service
        if self.foreign:
            labels["io.homebase.pilot.token"] = "different-owner"
        return labels

    def run(self, docker, args, **kwargs):
        self.calls.append(tuple(args))
        if args[:2] == ["context", "inspect"]:
            return 0, json.dumps("unix:///var/run/docker.sock")
        if args[0] == "info":
            if self.daemon_denied:
                raise pilot.PilotError("Sanitized fake Docker command failure.")
            return 0, json.dumps("fake-local-server")
        if args[0] in {"container", "network", "volume"} and args[1] == "ls":
            if not self.started and not self.project_exists:
                return 0, ""
            return 0, " ".join(sorted(pilot.SERVICES)) if args[0] == "container" else "owned-" + args[0]
        if args[:2] == ["container", "inspect"]:
            service = args[-1]
            state = {"Status": "running", "ExitCode": 0}
            if service == "migrate":
                state = {"Status": "exited", "ExitCode": 1 if self.failed_migration else 0}
            ports = {"8000/tcp": [{"HostIp": "0.0.0.0" if self.bad_port else "127.0.0.1", "HostPort": "49231"}]} if service == "web" else {}
            return 0, json.dumps({"labels": self.labels(docker, service), "state": state, "ports": ports,
                                 "image": docker.state["image"]})
        if args[0] in {"network", "volume"} and args[1] == "inspect":
            if self.unlabeled_named_resource and args[-1].endswith("_pilot-data"):
                return 0, "{}"
            if not self.started and not self.project_exists:
                return 1, ""
            return 0, json.dumps(self.labels(docker))
        if args[:2] == ["image", "inspect"]:
            labels = self.labels(docker)
            if self.foreign_image:
                labels["io.homebase.pilot.token"] = "different-image-owner"
            return (0, json.dumps(labels)) if self.image else (1, "")
        if args[:2] == ["image", "rm"]:
            self.image = False
            return 0, ""
        if args[0] == "compose":
            self.assert_explicit_compose(docker, args)
            if "build" in args:
                if self.build_failed:
                    raise pilot.PilotError("Sanitized fake compiler failure.")
                self.image = True
            if "up" in args:
                self.started = True
            if "down" in args:
                self.started = False
            return 0, ""
        raise AssertionError("Unexpected fake Docker command")

    @staticmethod
    def assert_explicit_compose(docker, args):
        assert args[args.index("--project-name") + 1] == docker.state["project"]
        assert args[args.index("--env-file") + 1] == str(docker.path / "pilot.env")
        assert args[args.index("--file") + 1] == str(docker.path / "compose.yaml")
        assert args[args.index("--project-directory") + 1] == str(docker.path)


class PilotTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="homebase-pilot-test-", dir="/tmp")
        self.path = Path(self.temp.name)
        self.path.rmdir()  # start must create a previously absent private directory.
        self.addCleanup(self.cleanup)
        self.fake = FakeDocker()
        fake_run = lambda docker, args, **kwargs: self.fake.run(docker, args, **kwargs)
        self.addCleanup(patch.stopall)
        patch.object(pilot.Docker, "run", fake_run).start()
        patch.object(pilot.shutil, "which", return_value="/fake/docker").start()
        patch.object(pilot, "http_ready", return_value=True).start()

    def cleanup(self):
        if self.path.is_symlink():
            self.path.unlink()
        self.temp.cleanup()

    def invoke(self, action, *extra):
        stdout, stderr = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
            code = pilot.main([action, "--state-dir", str(self.path), *extra])
        self.assertNotIn(str(self.path), stdout.getvalue() + stderr.getvalue())
        self.assertNotIn("DATABASE_URL", stdout.getvalue() + stderr.getvalue())
        self.assertNotIn("APP_KEY", stdout.getvalue() + stderr.getvalue())
        return code, stdout.getvalue(), stderr.getvalue()

    def test_start_status_stop_scopes_every_command_and_cleans_only_owned_resources(self):
        code, stdout, _ = self.invoke("start")
        self.assertEqual(code, 0)
        self.assertEqual(stdout, "Pilot ready.\nhttp://127.0.0.1:49231\n")
        state = pilot.load_state(self.path)
        self.assertRegex(state["project"], pilot.PROJECT)
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o700)
        for name in ["state.json", "pilot.env", "compose.yaml"]:
            self.assertEqual((self.path / name).stat().st_mode & 0o777, 0o600)
        environment = (self.path / "pilot.env").read_text()
        self.assertIn('APP_ENV="production"', environment)
        self.assertIn('QUEUE_CONNECTION="database"', environment)
        self.assertIn('SESSION_DRIVER="database"', environment)
        self.assertIn('CACHE_STORE="database"', environment)
        self.assertIn('DATABASE_URL="sqlite:///app/storage/homebase.sqlite"', environment)
        self.assertNotIn("POSTGRES_PASSWORD", environment)
        self.assertNotIn("postgres:", environment)
        self.assertEqual(state["database"], "sqlite")
        self.assertIn('APP_KEY="base64:', environment)
        self.assertEqual(self.invoke("status")[:2], (0, "Pilot healthy.\nhttp://127.0.0.1:49231\n"))
        self.assertEqual(self.invoke("stop")[:2], (0, "Pilot stopped.\n"))
        self.assertFalse(self.fake.started)
        self.assertFalse(self.fake.image)
        self.assertEqual(pilot.load_state(self.path)["phase"], "stopped")
        down = [args for args in self.fake.calls if "down" in args]
        self.assertEqual(len(down), 1)
        self.assertIn("--volumes", down[0])
        self.assertNotIn("--rmi", down[0])
        self.assertFalse(any("prune" in args or "--force" in args for args in self.fake.calls))

    def test_existing_state_and_existing_project_never_build_or_clean(self):
        self.path.mkdir(mode=0o700)
        self.assertEqual(self.invoke("start")[0], 1)
        self.assertEqual(self.fake.calls, [])
        self.path.rmdir()
        self.fake.project_exists = True
        self.assertEqual(self.invoke("start")[0], 1)
        self.assertFalse(any("build" in args or "down" in args for args in self.fake.calls))
        self.assertEqual(pilot.load_state(self.path)["phase"], "failed")

    def test_inaccessible_daemon_reports_preflight_before_any_resource_commands(self):
        self.fake.daemon_denied = True
        code, stdout, error = self.invoke("start")
        self.assertEqual(code, 1)
        self.assertEqual(stdout, "")
        self.assertIn("Local Docker daemon is unavailable or inaccessible", error)
        state = pilot.load_state(self.path)
        self.assertEqual(state["phase"], "failed")
        self.assertEqual(state["stage"], "docker-access")
        self.assertFalse(state["resource_mutations_started"])
        self.assertEqual([call[0] for call in self.fake.calls], ["context", "info"])
        self.assertEqual(self.invoke("status")[0], 1)
        self.assertFalse(any("build" in args or "up" in args or "down" in args for args in self.fake.calls))

    def test_compiler_failure_has_distinct_fixed_error_and_preserved_build_stage(self):
        self.fake.build_failed = True
        code, stdout, error = self.invoke("start")
        self.assertEqual(code, 1)
        self.assertEqual(stdout, "")
        self.assertIn("Pilot image build failed or timed out", error)
        self.assertEqual(pilot.load_state(self.path)["stage"], "build")
        self.assertTrue(pilot.load_state(self.path)["resource_mutations_started"])
        self.assertFalse(any("up" in args or "down" in args for args in self.fake.calls))

    def test_project_prefix_and_state_permissions_guard_docker_access(self):
        self.assertEqual(self.invoke("start", "--project", "homebase")[0], 1)
        self.assertFalse(self.path.exists())
        self.path.mkdir(mode=0o755)
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertEqual(self.fake.calls, [])

    def test_symlink_state_is_refused_without_docker_access(self):
        with tempfile.TemporaryDirectory() as other:
            self.path.symlink_to(other, target_is_directory=True)
            self.assertEqual(self.invoke("start")[0], 1)
            self.assertEqual(self.invoke("stop")[0], 1)
            self.assertEqual(self.fake.calls, [])

    def test_modified_configuration_and_unsafe_env_modes_refuse_stop(self):
        self.assertEqual(self.invoke("start")[0], 0)
        original = (self.path / "compose.yaml").read_bytes()
        (self.path / "compose.yaml").write_bytes(original + b"\nexternal: true\n")
        count = len(self.fake.calls)
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertEqual(count, len(self.fake.calls))
        (self.path / "compose.yaml").write_bytes(original)
        (self.path / "pilot.env").chmod(0o644)
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertEqual(count, len(self.fake.calls))

    def test_foreign_labels_prevent_every_removal(self):
        self.assertEqual(self.invoke("start")[0], 0)
        self.fake.foreign = True
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertTrue(self.fake.started)
        self.assertTrue(self.fake.image)
        self.assertFalse(any("down" in args or args[:2] == ("image", "rm") for args in self.fake.calls))

    def test_foreign_image_label_prevents_cleanup_without_force_removal(self):
        self.assertEqual(self.invoke("start")[0], 0)
        self.fake.foreign_image = True
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertTrue(self.fake.started)
        self.assertTrue(self.fake.image)
        self.assertFalse(any("down" in args or args[:2] == ("image", "rm") for args in self.fake.calls))

    def test_non_loopback_publication_fails_closed_and_preserves_state(self):
        self.fake.bad_port = True
        self.assertEqual(self.invoke("start")[0], 1)
        self.assertEqual(pilot.load_state(self.path)["phase"], "failed")
        self.assertFalse(any("down" in args for args in self.fake.calls))
        self.assertEqual(self.invoke("stop")[0], 0)
        self.assertFalse(self.fake.started)

    def test_unlabeled_named_volume_collision_is_not_removed(self):
        self.assertEqual(self.invoke("start")[0], 0)
        self.fake.unlabeled_named_resource = True
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertTrue(self.fake.started)
        self.assertFalse(any("down" in args for args in self.fake.calls))

    def test_failed_migration_and_health_deadline_preserve_state(self):
        self.fake.failed_migration = True
        self.assertEqual(self.invoke("start")[0], 1)
        self.assertEqual(pilot.load_state(self.path)["phase"], "failed")
        self.assertTrue(self.fake.started)
        self.fake.failed_migration = False
        self.assertEqual(self.invoke("stop")[0], 0)

    def test_bounded_unhealthy_startup_does_not_clean_or_print_secrets(self):
        with patch.object(pilot, "http_ready", return_value=False), patch.object(pilot.time, "sleep"), patch.object(pilot.time, "monotonic", side_effect=[0, 0, 2]):
            code, stdout, error = self.invoke("start", "--wait-seconds", "1")
        self.assertEqual(code, 1)
        self.assertEqual(stdout, "")
        self.assertIn("State is preserved", error)
        self.assertEqual(pilot.load_state(self.path)["phase"], "failed")
        self.assertFalse(any("down" in args for args in self.fake.calls))

    def test_ambient_household_and_compose_environment_is_not_forwarded(self):
        state = {"endpoint": "unix:///var/run/docker.sock"}
        docker = pilot.Docker(self.path, state)
        with patch.dict(os.environ, {"APP_KEY": "do-not-forward", "DATABASE_URL": "do-not-forward", "COMPOSE_FILE": "do-not-forward", "COMPOSE_PROJECT_NAME": "homebase", "POSTGRES_PASSWORD": "do-not-forward", "DOCKER_HOST": "tcp://remote.invalid"}):
            env = docker.environment()
        for key in ["APP_KEY", "DATABASE_URL", "COMPOSE_FILE", "COMPOSE_PROJECT_NAME", "POSTGRES_PASSWORD", "DOCKER_HOST"]:
            self.assertNotIn(key, env)

    def test_remote_docker_endpoint_and_tampered_project_are_refused(self):
        with patch.dict(os.environ, {"DOCKER_HOST": "ssh://remote.invalid"}):
            self.assertEqual(self.invoke("start")[0], 1)
        self.assertEqual(self.fake.calls, [])
        state = pilot.load_state(self.path)
        state["project"] = "homebase"
        pilot.save_state(self.path, state)
        self.assertEqual(self.invoke("stop")[0], 1)
        self.assertEqual(self.fake.calls, [])

    def test_compose_has_only_ephemeral_loopback_web_port_and_no_external_resources(self):
        text = (pilot.REPO / "compose.pilot.yaml").read_text()
        self.assertEqual(text.count("ports:"), 1)
        self.assertIn('published: "0"', text)
        self.assertIn("host_ip: 127.0.0.1", text)
        self.assertNotIn("external:", text)
        self.assertNotIn("env_file: .env", text)
        self.assertIn("env_file: ${PILOT_ENV_FILE", text)
        self.assertIn('command: ["migrate", "--force"]', text)
        self.assertIn("pilot-data:/app/storage", text)
        self.assertNotIn("  db:", text)
        self.assertNotIn("postgres", text.lower())
        self.assertNotIn("POSTGRES_PASSWORD", text)

    def test_sqlite_pilot_readiness_has_no_database_server_dependency(self):
        self.assertEqual(self.invoke("start")[0], 0)
        self.assertEqual(pilot.SERVICES, {"migrate", "web", "worker", "scheduler"})
        state = pilot.load_state(self.path)
        docker = pilot.Docker(self.path, state)
        _, containers = pilot.resources(docker)
        self.assertEqual(pilot.ready_url(containers), "http://127.0.0.1:49231")


if __name__ == "__main__":
    unittest.main()
