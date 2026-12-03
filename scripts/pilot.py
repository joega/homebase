#!/usr/bin/env python3
"""Manage one disposable local Homebase pilot, without household configuration."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

REPO = Path(__file__).resolve().parent.parent
PROJECT = re.compile(r"homebase-pilot-[0-9a-f]{12,32}\Z")
NONCE = re.compile(r"[0-9a-f]{32}\Z")
SERVICES = {"db", "migrate", "web", "worker", "scheduler"}
LABEL_PREFIX = "io.homebase.pilot."
MAX_OUTPUT = 1024 * 1024


class PilotError(Exception):
    pass


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise PilotError("Invalid pilot arguments.")


def state_directory(raw):
    path = Path(os.path.abspath(raw))
    # A new direct child of /tmp makes ownership and cleanup unambiguous. No
    # recursive deletion of this path is ever performed by the script.
    if path.parent != Path("/tmp") or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,99}", path.name):
        raise PilotError("Use a dedicated state directory directly under /tmp.")
    for part in [*reversed(path.parents), path]:
        try:
            info = part.lstat()
        except FileNotFoundError:
            continue
        if stat.S_ISLNK(info.st_mode):
            raise PilotError("Pilot paths must not contain symbolic links.")
    if path.exists():
        info = path.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o700:
            raise PilotError("Pilot state must be an owned private 0700 directory.")
    return path


def private_file(path):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or stat.S_IMODE(info.st_mode) != 0o600:
        raise PilotError("Pilot state files must be owned regular 0600 files.")
    return path.read_bytes()


def write_private(path, data, replace=False):
    if isinstance(data, str):
        data = data.encode("utf-8")
    if not replace:
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0), 0o600)
        with os.fdopen(descriptor, "wb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        return
    private_file(path)
    descriptor, temporary = tempfile.mkstemp(prefix=".pilot-state-", dir=path.parent)
    try:
        with os.fdopen(descriptor, "wb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def save_state(path, state):
    write_private(path / "state.json", json.dumps(state, sort_keys=True, indent=2) + "\n", replace=True)


def load_state(path):
    state = json.loads(private_file(path / "state.json"))
    project, token = state.get("project", ""), state.get("token", "")
    if state.get("version") != 1 or not PROJECT.fullmatch(project) or not NONCE.fullmatch(token):
        raise PilotError("Pilot state identity is invalid.")
    expected_image = re.fullmatch(re.escape("homebase-pilot:" + project.removeprefix("homebase-pilot-") + "-") + r"[0-9a-f]{16}", state.get("image", ""))
    if not expected_image or state.get("phase") not in {"prepared", "starting", "ready", "failed", "stopped"}:
        raise PilotError("Pilot state identity is invalid.")
    for name, field in [("compose.yaml", "compose_sha256"), ("pilot.env", "environment_sha256")]:
        if hashlib.sha256(private_file(path / name)).hexdigest() != state.get(field):
            raise PilotError("Pilot configuration changed; cleanup was refused.")
    if state.get("endpoint") is not None and not local_endpoint(state["endpoint"]):
        raise PilotError("Pilot Docker endpoint must be a local Unix socket.")
    return state


def local_endpoint(value):
    return isinstance(value, str) and value.startswith("unix:///") and "\n" not in value and "\r" not in value and "?" not in value


class Docker:
    def __init__(self, path, state):
        self.path, self.state = path, state
        self.executable = shutil.which("docker")
        if not self.executable:
            raise PilotError("Docker is unavailable. Pilot state is preserved.")

    def environment(self):
        # Compose interpolation must not pick up APP_KEY, DATABASE_URL,
        # COMPOSE_FILE or another household's ambient configuration.
        allowed = {"PATH", "HOME", "USER", "LOGNAME", "XDG_RUNTIME_DIR", "DOCKER_CONFIG"}
        if not self.state.get("endpoint"):
            allowed |= {"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH"}
        env = {key: value for key, value in os.environ.items() if key in allowed}
        if env.get("DOCKER_HOST") and not local_endpoint(env["DOCKER_HOST"]):
            raise PilotError("Pilot Docker endpoint must be a local Unix socket.")
        return env

    def run(self, arguments, timeout=30, allow_failure=False):
        command = [self.executable]
        if self.state.get("endpoint"):
            command += ["--host", self.state["endpoint"]]
        command += arguments
        # Subprocess streams are private temporary buffers and never copied to
        # the terminal or retained as logs (inspect never requests Config.Env).
        with tempfile.TemporaryFile(dir=self.path) as output, tempfile.TemporaryFile(dir=self.path) as errors:
            try:
                result = subprocess.run(command, cwd=self.path, env=self.environment(), stdin=subprocess.DEVNULL,
                                        stdout=output, stderr=errors, timeout=timeout, check=False)
            except (OSError, subprocess.TimeoutExpired):
                raise PilotError("Pilot command failed or timed out. State is preserved.") from None
            if result.returncode and not allow_failure:
                raise PilotError("Pilot command failed. State is preserved.")
            output.seek(0)
            value = output.read(MAX_OUTPUT + 1)
            if len(value) > MAX_OUTPUT:
                raise PilotError("Pilot command output exceeded its bound. State is preserved.")
            return result.returncode, value.decode("utf-8")

    def compose(self, arguments, timeout=30):
        return self.run(["compose", "--project-name", self.state["project"], "--file", str(self.path / "compose.yaml"),
                         "--env-file", str(self.path / "pilot.env"), "--project-directory", str(self.path), *arguments], timeout=timeout)

    def discover(self):
        if self.state.get("endpoint"):
            self.check_access()
            return
        host = os.environ.get("DOCKER_HOST")
        if host:
            if not local_endpoint(host):
                raise PilotError("Pilot Docker endpoint must be a local Unix socket.")
            endpoint = host
        else:
            _, raw = self.run(["context", "inspect", "--format", "{{json .Endpoints.docker.Host}}"])
            endpoint = json.loads(raw)
        if not local_endpoint(endpoint):
            raise PilotError("Pilot Docker endpoint must be a local Unix socket.")
        self.state["endpoint"] = endpoint
        save_state(self.path, self.state)
        self.check_access()

    def check_access(self):
        try:
            self.run(["info", "--format", "{{json .ServerVersion}}"])
        except PilotError:
            raise PilotError("Local Docker daemon is unavailable or inaccessible. Pilot state is preserved.") from None


def identities(docker, kind):
    plural = {"container": "container", "network": "network", "volume": "volume"}[kind]
    args = [plural, "ls"]
    if kind == "container":
        args += ["--all"]
    args += ["--quiet", "--filter", "label=com.docker.compose.project=" + docker.state["project"]]
    _, output = docker.run(args)
    return output.split()


def verify_labels(labels, state):
    if not isinstance(labels, dict) or labels.get("com.docker.compose.project") != state["project"] or labels.get("io.homebase.pilot") != "true" or labels.get(LABEL_PREFIX + "project") != state["project"] or labels.get(LABEL_PREFIX + "token") != state["token"]:
        raise PilotError("Pilot ownership could not be verified. Nothing was removed.")


def named_resources(docker, verify=True):
    present = False
    for kind, suffix in (("network", "_default"), ("volume", "_pilot-data")):
        code, raw = docker.run([kind, "inspect", "--format", "{{json .Labels}}", docker.state["project"] + suffix], allow_failure=True)
        if code == 0:
            present = True
            if verify:
                verify_labels(json.loads(raw), docker.state)
    return present


def resources(docker, validate_network=True):
    found = {kind: identities(docker, kind) for kind in ("container", "network", "volume")}
    containers = []
    for identity in found["container"]:
        _, raw = docker.run(["container", "inspect", "--format", '{"labels":{{json .Config.Labels}},"state":{{json .State}},"ports":{{json .NetworkSettings.Ports}},"image":{{json .Config.Image}}}', identity])
        item = json.loads(raw)
        verify_labels(item["labels"], docker.state)
        service = item["labels"].get("com.docker.compose.service")
        if service not in SERVICES or service != "db" and item.get("image") != docker.state["image"]:
            raise PilotError("Unexpected pilot container identity. Nothing was removed.")
        for port, bindings in (item.get("ports") or {}).items():
            if validate_network and bindings and (service != "web" or port != "8000/tcp" or any(binding.get("HostIp") != "127.0.0.1" for binding in bindings)):
                raise PilotError("Pilot networking is not isolated. Nothing was removed.")
        item["service"] = service
        containers.append(item)
    for kind in ("network", "volume"):
        for identity in found[kind]:
            _, raw = docker.run([kind, "inspect", "--format", "{{json .Labels}}", identity])
            verify_labels(json.loads(raw), docker.state)
    # Compose can address its declared network/volume by name during down.
    # Catch even a name collision that lacks the project label used above.
    named_resources(docker)
    return found, containers


def image_exists(docker, check_labels=True):
    code, raw = docker.run(["image", "inspect", "--format", "{{json .Config.Labels}}", docker.state["image"]], allow_failure=True)
    if code:
        return False
    if check_labels:
        labels = json.loads(raw)
        if labels.get(LABEL_PREFIX + "project") != docker.state["project"] or labels.get(LABEL_PREFIX + "token") != docker.state["token"] or labels.get("io.homebase.pilot") != "true":
            raise PilotError("Pilot image ownership could not be verified. Nothing was removed.")
    return True


def ready_url(containers):
    services = {}
    for item in containers:
        if item["service"] in services:
            raise PilotError("Unexpected duplicate pilot services. State is preserved.")
        services[item["service"]] = item
    migration = services.get("migrate", {}).get("state", {})
    if migration.get("Status") == "exited" and migration.get("ExitCode") != 0:
        raise PilotError("Pilot migration failed. State is preserved.")
    if set(services) != SERVICES or migration.get("Status") != "exited" or migration.get("ExitCode") != 0:
        return None
    for name in ("db", "web", "worker", "scheduler"):
        if services[name]["state"].get("Status") != "running":
            return None
    if services["db"]["state"].get("Health", {}).get("Status") != "healthy":
        return None
    bindings = (services["web"].get("ports") or {}).get("8000/tcp") or []
    if len(bindings) != 1 or bindings[0].get("HostIp") != "127.0.0.1":
        return None
    port = bindings[0].get("HostPort", "")
    if not port.isdecimal() or not 1 <= int(port) <= 65535:
        raise PilotError("Pilot web port is invalid. State is preserved.")
    return "http://127.0.0.1:" + port


def http_ready(url):
    try:
        # Ignore ambient proxy settings; this request must remain on loopback.
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, request, file, code, message, headers, target):
                return None
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
        with opener.open(url + "/up", timeout=3) as response:
            return response.status == 200
    except (OSError, urllib.error.URLError):
        return False


def initialize(path, project):
    if path.exists():
        raise PilotError("Pilot state already exists. Choose a new state directory.")
    if not PROJECT.fullmatch(project):
        raise PilotError("Pilot project must use the reserved random project prefix.")
    path.mkdir(mode=0o700)
    path.chmod(0o700)
    compose = (REPO / "compose.pilot.yaml").read_bytes()
    token = secrets.token_hex(16)
    image = "homebase-pilot:" + project.removeprefix("homebase-pilot-") + "-" + secrets.token_hex(8)
    password = secrets.token_hex(32)
    values = {
        "PILOT_PROJECT": project, "PILOT_IMAGE": image, "PILOT_TOKEN": token,
        "PILOT_ENV_FILE": str(path / "pilot.env"), "PILOT_REPO": str(REPO),
        "POSTGRES_PASSWORD": password,
        "APP_NAME": "Homebase isolated pilot", "APP_ENV": "production", "APP_DEBUG": "false",
        "APP_URL": "http://127.0.0.1", "APP_KEY": "base64:" + base64.b64encode(secrets.token_bytes(32)).decode(),
        "DATABASE_URL": "postgres://homebase:" + password + "@db:5432/homebase?sslmode=disable",
        "SERVER_HOST": "0.0.0.0", "SERVER_PORT": "8000", "SESSION_DRIVER": "database",
        "CACHE_STORE": "database", "QUEUE_CONNECTION": "database", "LOG_CHANNEL": "stderr",
        "CACHE_PREFIX": "homebase_pilot_cache_",
        "MAIL_MAILER": "log", "SMS_SENDER": "log", "BROADCAST_CONNECTION": "discard",
        "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory", "OTEL_SDK_DISABLED": "true",
    }
    if any(any(character in value for character in "\n\r$") for value in values.values()):
        raise PilotError("Pilot configuration contains unsupported path characters.")
    environment = "".join(key + "=" + json.dumps(value, ensure_ascii=False) + "\n" for key, value in values.items()).encode()
    write_private(path / "compose.yaml", compose)
    write_private(path / "pilot.env", environment)
    state = {"version": 1, "project": project, "image": image, "token": token, "phase": "prepared", "endpoint": None,
             "resource_mutations_started": False,
             "compose_sha256": hashlib.sha256(compose).hexdigest(), "environment_sha256": hashlib.sha256(environment).hexdigest()}
    write_private(path / "state.json", json.dumps(state, sort_keys=True, indent=2) + "\n")
    return state


def start(path, project, wait_seconds):
    state = initialize(path, project)
    try:
        state["stage"] = "docker-access"
        save_state(path, state)
        docker = Docker(path, state)
        docker.discover()
        state["stage"] = "resource-preflight"
        save_state(path, state)
        if any(identities(docker, kind) for kind in ("container", "network", "volume")) or named_resources(docker, verify=False) or image_exists(docker, check_labels=False):
            raise PilotError("Pilot project or image already exists. Nothing was changed.")
        state["phase"] = "starting"
        state["stage"] = "compose-config"
        save_state(path, state)
        docker.compose(["config", "--quiet"])
        state["stage"] = "build"
        state["resource_mutations_started"] = True
        save_state(path, state)
        docker.compose(["build", "migrate"], timeout=900)
        state["stage"] = "startup"
        save_state(path, state)
        docker.compose(["up", "--detach", "--no-build"], timeout=180)
        state["stage"] = "health"
        save_state(path, state)
        deadline = time.monotonic() + wait_seconds
        while time.monotonic() < deadline:
            _, containers = resources(docker)
            url = ready_url(containers)
            if url and http_ready(url):
                state["phase"] = "ready"
                state["stage"] = "ready"
                save_state(path, state)
                print("Pilot ready.")
                print(url)
                return
            time.sleep(1)
        raise PilotError("Pilot health wait expired. State is preserved.")
    except (PilotError, OSError, ValueError, KeyError, TypeError) as error:
        state["phase"] = "failed"
        save_state(path, state)
        if state["stage"] == "build":
            raise PilotError("Pilot image build failed or timed out. State is preserved.") from None
        if state["stage"] == "compose-config":
            raise PilotError("Pilot Compose configuration failed. State is preserved.") from None
        if state["stage"] == "startup":
            raise PilotError("Pilot Compose startup failed or timed out. State is preserved.") from None
        raise error


def status(path, state):
    docker = Docker(path, state)
    docker.discover()
    _, containers = resources(docker)
    if state["phase"] == "stopped" and not containers:
        print("Pilot stopped.")
        return
    url = ready_url(containers)
    if not url or not http_ready(url):
        raise PilotError("Pilot is not ready. State is preserved.")
    print("Pilot healthy.")
    print(url)


def stop(path, state):
    docker = Docker(path, state)
    docker.discover()
    resources(docker, validate_network=False)  # Verify ownership even if startup networking failed.
    owned_image = image_exists(docker)
    docker.compose(["down", "--volumes", "--remove-orphans", "--timeout", "90"], timeout=180)
    if any(identities(docker, kind) for kind in ("container", "network", "volume")):
        raise PilotError("Pilot cleanup is incomplete. State is preserved.")
    if owned_image:
        docker.run(["image", "rm", state["image"]])
    state["phase"] = "stopped"
    save_state(path, state)
    print("Pilot stopped.")


def main(argv=None):
    parser = SafeParser(description=__doc__)
    parser.add_argument("action", choices=["start", "status", "stop"], help="Status reports inaccessible Docker separately from build/start failures.")
    parser.add_argument("--state-dir", required=True, help="New private direct child of /tmp for start; same directory later.")
    parser.add_argument("--project", help="Optional homebase-pilot-<12–32 random hex> identity for start only.")
    parser.add_argument("--wait-seconds", type=int, default=90, help="Bounded post-start health wait, 1–300 seconds.")
    try:
        args = parser.parse_args(argv)
        if not 1 <= args.wait_seconds <= 300 or args.action != "start" and args.project:
            raise PilotError("Invalid pilot arguments.")
        path = state_directory(args.state_dir)
        if args.action == "start":
            start(path, args.project or "homebase-pilot-" + secrets.token_hex(8), args.wait_seconds)
        else:
            state = load_state(path)
            (status if args.action == "status" else stop)(path, state)
    except PilotError as error:
        print(str(error), file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        print("Pilot state or command is invalid. State is preserved.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
