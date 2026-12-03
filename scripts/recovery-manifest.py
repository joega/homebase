#!/usr/bin/env python3
"""Hash explicitly supplied protected recovery artifacts; never decode secrets."""

import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
import tempfile


class ManifestError(Exception):
    pass


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise ManifestError("Invalid manifest arguments.")


def checked_path(raw):
    path = Path(os.path.abspath(raw))
    for component in [*reversed(path.parents), path]:
        try:
            info = component.lstat()
        except FileNotFoundError:
            if component != path:
                raise ManifestError("An artifact directory is missing.")
            continue
        if stat.S_ISLNK(info.st_mode):
            raise ManifestError("Symbolic links are not allowed.")
    return path


def file_evidence(raw, private):
    path = checked_path(raw)
    named_before = path.lstat()
    if not stat.S_ISREG(named_before.st_mode):
        raise ManifestError("Artifacts must be readable regular files.")
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0)
    with os.fdopen(os.open(path, flags), "rb") as stream:
        before = os.fstat(stream.fileno())
        mode = stat.S_IMODE(before.st_mode)
        if not stat.S_ISREG(before.st_mode) or not mode & stat.S_IRUSR:
            raise ManifestError("Artifacts must be readable regular files.")
        if private and (mode not in (0o400, 0o600) or before.st_uid != os.geteuid()):
            raise ManifestError("Protected artifact permissions must be 0600 or 0400.")
        if not private and (mode & 0o7022 or before.st_uid not in (0, os.geteuid())):
            raise ManifestError("Binary ownership or write permissions are unsafe.")
        if before.st_size == 0:
            raise ManifestError("Recovery artifacts must not be empty.")
        digest = hashlib.sha256()
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
        after = os.fstat(stream.fileno())
    named = path.lstat()
    identity = lambda info: (info.st_dev, info.st_ino, info.st_size,
                             info.st_mtime_ns, info.st_ctime_ns, info.st_mode)
    if identity(before) != identity(named_before) or identity(before) != identity(after) or identity(before) != identity(named):
        raise ManifestError("An artifact changed while hashing.")
    return path, (before.st_dev, before.st_ino), {
        "sha256": digest.hexdigest(), "bytes": before.st_size,
        "mode": format(mode, "04o"),
    }


def atomic_manifest(path, contents, overwrite):
    parent = path.parent
    info = parent.stat()
    if not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) & 0o077 or info.st_uid != os.geteuid():
        raise ManifestError("The output directory must be private and owned by the current user.")
    if path.exists():
        old = path.lstat()
        if not stat.S_ISREG(old.st_mode) or old.st_uid != os.geteuid() or stat.S_IMODE(old.st_mode) & 0o077:
            raise ManifestError("Existing output permissions are unsafe.")
        if not overwrite:
            raise ManifestError("Output already exists; explicit --overwrite is required.")
    descriptor, temporary = tempfile.mkstemp(prefix=".recovery-manifest-", dir=parent)
    try:
        with os.fdopen(descriptor, "w", encoding="utf-8") as stream:
            os.fchmod(stream.fileno(), 0o600)
            json.dump(contents, stream, sort_keys=True, indent=2)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        if overwrite:
            os.replace(temporary, path)
        else:
            # link is atomic and refuses even an output created after our check.
            os.link(temporary, path, follow_symlinks=False)
            os.unlink(temporary)
        directory = os.open(parent, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        try:
            os.unlink(temporary)
        except FileNotFoundError:
            pass


def create_manifest(args):
    output = checked_path(args.output)
    dump_path, dump_identity, dump = file_evidence(args.dump, True)
    binary_path, binary_identity, binary = file_evidence(args.binary, False)
    sources = [(dump_path, dump_identity), (binary_path, binary_identity)]
    environment = {"state": "missing-not-restore-ready"}
    if args.environment_backup:
        env_path, env_identity, evidence = file_evidence(args.environment_backup, True)
        sources.append((env_path, env_identity))
        environment = {"state": "protected-backup-recorded", **evidence}
    if args.for_restore and not args.environment_backup:
        raise ManifestError("A protected environment backup is required for restore readiness.")
    if args.schema_identity and not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._+-]{0,159}", args.schema_identity):
        raise ManifestError("Schema identity must be an explicit release or migration identifier.")
    if args.for_restore and not args.schema_identity:
        raise ManifestError("An explicit schema identity is required for restore readiness.")
    image = {"state": "binary-only-no-container-identity-recorded"}
    if args.image_digest:
        if "://" in args.image_digest or not re.fullmatch(r"(?:[a-z0-9][a-z0-9./:_-]*@)?sha256:[0-9a-f]{64}", args.image_digest):
            raise ManifestError("Image identity must be an immutable SHA-256 digest.")
        image = {"state": "recorded", "digest": args.image_digest}
    output_identity = None
    if output.exists():
        info = output.lstat()
        output_identity = (info.st_dev, info.st_ino)
    if any(output == path or output_identity == identity for path, identity in sources):
        raise ManifestError("Output must be separate from every input artifact.")
    if len(set(identity for _, identity in sources)) != len(sources):
        raise ManifestError("Each input artifact must be a separate file.")
    contents = {
        "manifest_version": 1, "application": "homebase",
        "created_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "readiness": "artifacts-recorded-rehearsal-still-required" if args.for_restore else "preparation-only",
        "schema_identity": args.schema_identity or "not-recorded",
        "binary": binary, "dump": dump, "image_identity": image,
        "environment_backup": environment,
    }
    atomic_manifest(output, contents, args.overwrite)


def main(argv=None):
    parser = SafeParser(description=__doc__)
    parser.add_argument("--dump", required=True, help="Explicit protected standalone SQLite backup.")
    parser.add_argument("--binary", required=True, help="Exact application binary for this backup.")
    parser.add_argument("--output", required=True, help="Private JSON destination, without input paths.")
    parser.add_argument("--image-digest", help="Immutable image identity when containers are used.")
    parser.add_argument("--schema-identity", help="Release/migration identity verified against the backup.")
    parser.add_argument("--environment-backup", help="Explicit protected backup, hashed without decoding.")
    parser.add_argument("--for-restore", action="store_true", help="Require environment backup and schema identity.")
    parser.add_argument("--overwrite", action="store_true", help="Explicitly replace a separate existing manifest.")
    try:
        create_manifest(parser.parse_args(argv))
    except ManifestError as error:
        print(str(error), file=sys.stderr)
        return 1
    except (OSError, ValueError, OverflowError):
        print("Recovery manifest could not be created; inspect artifact access privately.", file=sys.stderr)
        return 1
    print("Recovery manifest created.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
