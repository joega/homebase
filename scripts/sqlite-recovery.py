#!/usr/bin/env python3
"""Create consistent private SQLite backups and restore only to a fresh file."""

import argparse
import contextlib
import hashlib
import math
import os
from pathlib import Path
import sqlite3
import stat
import sys
import tempfile
import time


class RecoveryError(Exception):
    pass


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise RecoveryError("Invalid SQLite recovery arguments.")


def checked_path(raw, missing=False):
    path = Path(os.path.abspath(raw))
    for component in [*reversed(path.parents), path]:
        try:
            info = component.lstat()
        except FileNotFoundError:
            if missing and component == path:
                continue
            raise RecoveryError("A recovery path is unavailable.")
        if stat.S_ISLNK(info.st_mode) or component != path and not stat.S_ISDIR(info.st_mode):
            raise RecoveryError("Recovery paths must not contain symbolic links.")
    return path


def identity(info):
    return (info.st_dev, info.st_ino, info.st_mode, info.st_uid, info.st_gid)


def unchanged_identity(path, stream, initial, frozen=False):
    named = checked_path(str(path)).lstat()
    opened = os.fstat(stream.fileno())
    if identity(named) != identity(initial) or identity(opened) != identity(initial):
        raise RecoveryError("The source identity changed during recovery.")
    if frozen and any((info.st_size, info.st_mtime_ns, info.st_ctime_ns) !=
                      (initial.st_size, initial.st_mtime_ns, initial.st_ctime_ns)
                      for info in (named, opened)):
        raise RecoveryError("The protected backup changed during recovery.")


def sha256(stream):
    stream.seek(0)
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
    return digest.hexdigest()


def no_sidecars(path):
    for suffix in ("-wal", "-shm", "-journal"):
        sidecar = Path(str(path) + suffix)
        try:
            info = sidecar.lstat()
        except FileNotFoundError:
            continue
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or info.st_size:
            raise RecoveryError("A standalone backup must not depend on SQLite sidecars.")


def safe_live_sidecars(path):
    for suffix in ("-wal", "-shm", "-journal"):
        try:
            info = Path(str(path) + suffix).lstat()
        except FileNotFoundError:
            continue
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            raise RecoveryError("Live SQLite companions must be regular files without aliases.")


def fresh_destination(path):
    for suffix in ("", "-wal", "-shm", "-journal"):
        try:
            Path(str(path) + suffix).lstat()
        except FileNotFoundError:
            continue
        raise RecoveryError("The recovery destination and its companions must not exist.")


def integrity(connection):
    cursor = connection.execute("PRAGMA integrity_check")
    try:
        if cursor.fetchone() != ("ok",) or cursor.fetchone() is not None:
            raise RecoveryError("The SQLite backup did not pass integrity verification.")
    finally:
        cursor.close()


def sync_directory(path):
    descriptor = os.open(path, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def recover(args):
    if args.max_bytes <= 0 or not math.isfinite(args.timeout) or args.timeout <= 0:
        raise RecoveryError("SQLite recovery byte and time bounds must be positive.")
    source = checked_path(args.source)
    output = checked_path(args.output, missing=True)
    fresh_destination(output)
    parent = output.parent.stat()
    if parent.st_uid != os.geteuid() or stat.S_IMODE(parent.st_mode) & 0o077:
        raise RecoveryError("The recovery destination directory must be private and owned by the current user.")
    before = source.lstat()
    if not stat.S_ISREG(before.st_mode) or before.st_nlink != 1 or not stat.S_IMODE(before.st_mode) & 0o444 or before.st_size == 0 or before.st_size > args.max_bytes:
        raise RecoveryError("The source must be a readable bounded regular SQLite file.")
    restore = args.operation == "restore"
    if restore:
        if len(args.sha256) != 64 or any(c not in "0123456789abcdef" for c in args.sha256):
            raise RecoveryError("Restore requires the canonical expected backup SHA-256.")
        if before.st_uid != os.geteuid() or stat.S_IMODE(before.st_mode) not in (0o400, 0o600):
            raise RecoveryError("Protected backup permissions must be 0600 or 0400.")
        no_sidecars(source)
    else:
        safe_live_sidecars(source)
    temporary = None
    published = False
    try:
        flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0)
        with os.fdopen(os.open(source, flags), "rb") as pinned:
            unchanged_identity(source, pinned, before, frozen=restore)
            if restore and sha256(pinned) != args.sha256:
                raise RecoveryError("The protected backup SHA-256 does not match.")
            descriptor, name = tempfile.mkstemp(prefix=".sqlite-recovery-", dir=output.parent)
            temporary = Path(name)
            os.fchmod(descriptor, 0o600)
            os.close(descriptor)
            # mode=ro uses SQLite's online backup semantics and includes committed
            # WAL. Unlike frozen legacy acquisition, a live backup may use/update
            # source SHM read bookkeeping, but it never executes source writes.
            uri = source.as_uri() + ("?mode=ro&immutable=1" if restore else "?mode=ro")
            deadline = time.monotonic() + args.timeout
            with contextlib.closing(sqlite3.connect(uri, uri=True, timeout=0)) as original:
                page_size = original.execute("PRAGMA page_size").fetchone()[0]
                page_count = original.execute("PRAGMA page_count").fetchone()[0]
                if page_size <= 0 or page_count <= 0 or page_size * page_count > args.max_bytes:
                    raise RecoveryError("The SQLite snapshot exceeds its byte limit.")
                with contextlib.closing(sqlite3.connect(str(temporary), timeout=0)) as destination:
                    destination.set_progress_handler(lambda: int(time.monotonic() > deadline), 1000)
                    def progress(status, remaining, total):
                        if time.monotonic() > deadline or total * page_size > args.max_bytes:
                            raise RecoveryError("SQLite backup exceeded its bounded time or size.")
                        if status not in (sqlite3.SQLITE_OK, sqlite3.SQLITE_DONE, sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED):
                            raise RecoveryError("The SQLite online backup could not be completed.")
                    original.backup(destination, pages=256, progress=progress, sleep=0.01)
                    if destination.execute("PRAGMA journal_mode=DELETE").fetchone() != ("delete",):
                        raise RecoveryError("The SQLite backup journal mode could not be finalized.")
                    destination.commit()
                    integrity(destination)
            no_sidecars(temporary)
            if temporary.stat().st_size > args.max_bytes:
                raise RecoveryError("The SQLite snapshot exceeds its byte limit.")
            unchanged_identity(source, pinned, before, frozen=restore)
            if restore:
                no_sidecars(source)
                if sha256(pinned) != args.sha256:
                    raise RecoveryError("The protected backup changed during restore.")
            else:
                safe_live_sidecars(source)
            with temporary.open("rb") as stream:
                os.fsync(stream.fileno())
            fresh_destination(output)
            os.link(temporary, output, follow_symlinks=False)
            published = True
            sync_directory(output.parent)
        temporary.unlink()
        temporary = None
        sync_directory(output.parent)
    except BaseException:
        if published:
            output.unlink(missing_ok=True)
        if temporary is not None:
            for suffix in ("", "-wal", "-shm", "-journal"):
                Path(str(temporary) + suffix).unlink(missing_ok=True)
        raise


def main(argv=None):
    parser = SafeParser(description=__doc__)
    parser.add_argument("operation", choices=("backup", "restore"))
    parser.add_argument("--source", required=True, help="Explicit live database or protected standalone backup.")
    parser.add_argument("--output", required=True, help="New destination file in an existing private owned directory.")
    parser.add_argument("--sha256", default="", help="Mandatory expected standalone backup identity for restore.")
    parser.add_argument("--max-bytes", type=int, default=1 << 30, help="Maximum logical database bytes (default 1 GiB).")
    parser.add_argument("--timeout", type=float, default=60, help="Bounded online backup duration in seconds (default 60).")
    try:
        recover(parser.parse_args(argv))
    except RecoveryError as error:
        print(str(error), file=sys.stderr)
        return 1
    except (Exception, KeyboardInterrupt):
        print("SQLite recovery failed; inspect protected source and destination privately.", file=sys.stderr)
        return 1
    print("Private SQLite recovery artifact created.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
