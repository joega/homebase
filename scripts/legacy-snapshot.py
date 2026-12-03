#!/usr/bin/env python3
"""Acquire a private standalone SQLite snapshot from an operator-frozen source."""

import argparse
import contextlib
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import stat
import struct
import sys
import tempfile


DEFAULT_MAX_BYTES = 1 << 30
CHUNK_BYTES = 1 << 20
JOURNAL_MAGIC = bytes.fromhex("d9d505f920a163d7")
SUFFIXES = {"database": "", "wal": "-wal", "shm": "-shm", "journal": "-journal"}


class SnapshotError(Exception):
    """Fixed diagnostics only: never include paths, SQL, or source row values."""


class SafeParser(argparse.ArgumentParser):
    def error(self, message):
        raise SnapshotError("Invalid snapshot arguments.")


def checked_path(raw, missing_final=False):
    path = Path(os.path.abspath(raw))
    for component in [*reversed(path.parents), path]:
        try:
            info = component.lstat()
        except FileNotFoundError:
            if missing_final and component == path:
                continue
            raise SnapshotError("A required snapshot path is unavailable.")
        if stat.S_ISLNK(info.st_mode):
            raise SnapshotError("Symbolic links are not allowed.")
        if component != path and not stat.S_ISDIR(info.st_mode):
            raise SnapshotError("Snapshot path directories are invalid.")
    return path


def identity(info):
    # atime can change from a permitted read. Every identity/write marker must
    # remain fixed, including ctime even if a writer restores the old mtime.
    return (info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns,
            info.st_ctime_ns, info.st_mode, info.st_uid, info.st_gid)


def hash_stream(stream, size):
    stream.seek(0)
    digest = hashlib.sha256()
    remaining = size
    while remaining:
        chunk = stream.read(min(CHUNK_BYTES, remaining))
        if not chunk:
            raise SnapshotError("The frozen source changed during acquisition.")
        digest.update(chunk)
        remaining -= len(chunk)
    if stream.read(1):
        raise SnapshotError("The frozen source changed during acquisition.")
    return digest.hexdigest()


def pin_sources(source, stack, maximum):
    pinned = {}
    total = 0
    files = set()
    for role, suffix in SUFFIXES.items():
        path = Path(str(source) + suffix)
        try:
            info = path.lstat()
        except FileNotFoundError:
            if role == "database":
                raise SnapshotError("The source database is unavailable.")
            pinned[role] = None
            continue
        if not stat.S_ISREG(info.st_mode) or not stat.S_IMODE(info.st_mode) & 0o444:
            raise SnapshotError("Source files must be readable regular files without symlinks.")
        file_identity = (info.st_dev, info.st_ino)
        if file_identity in files:
            raise SnapshotError("Source database and sidecars must be separate files.")
        files.add(file_identity)
        total += info.st_size
        if total > maximum or role == "database" and info.st_size == 0:
            raise SnapshotError("The source exceeds the acquisition byte limit or is empty.")
        flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0)
        stream = stack.enter_context(os.fdopen(os.open(path, flags), "rb"))
        if identity(info) != identity(os.fstat(stream.fileno())):
            raise SnapshotError("The frozen source changed during acquisition.")
        digest = hash_stream(stream, info.st_size)
        if identity(info) != identity(os.fstat(stream.fileno())):
            raise SnapshotError("The frozen source changed during acquisition.")
        pinned[role] = {"path": path, "stream": stream, "identity": identity(info),
                        "bytes": info.st_size, "sha256": digest}
    wal, shm, journal = (pinned[role] for role in ("wal", "shm", "journal"))
    if journal and journal["bytes"] and any(item and item["bytes"] for item in (wal, shm)):
        raise SnapshotError("Conflicting source journal families are not supported.")
    if shm and shm["bytes"] and wal is None:
        raise SnapshotError("The source WAL sidecars are incomplete.")
    # A hot multi-database rollback journal may refer to an external original
    # super-journal. Never let the copied pager follow that source path.
    if journal and journal["bytes"] >= 16:
        stream = journal["stream"]
        stream.seek(-16, os.SEEK_END)
        footer = stream.read(16)
        length = struct.unpack(">I", footer[:4])[0]
        if footer[-8:] == JOURNAL_MAGIC and 0 < length <= journal["bytes"] - 16:
            raise SnapshotError("Multi-database rollback journals require separate reviewed acquisition.")
    return pinned


def verify_sources(pinned):
    for item in pinned.values():
        if item is None:
            continue
        checked_path(str(item["path"]))
        if identity(item["path"].lstat()) != item["identity"] or identity(os.fstat(item["stream"].fileno())) != item["identity"]:
            raise SnapshotError("The frozen source changed during acquisition.")
        if hash_stream(item["stream"], item["bytes"]) != item["sha256"]:
            raise SnapshotError("The frozen source changed during acquisition.")
        if identity(os.fstat(item["stream"].fileno())) != item["identity"]:
            raise SnapshotError("The frozen source changed during acquisition.")
    source = pinned["database"]["path"]
    for role, suffix in SUFFIXES.items():
        path = Path(str(source) + suffix)
        try:
            info = path.lstat()
        except FileNotFoundError:
            if pinned[role] is not None:
                raise SnapshotError("The frozen source changed during acquisition.")
            continue
        if pinned[role] is None or identity(info) != pinned[role]["identity"]:
            raise SnapshotError("The frozen source changed during acquisition.")


def private_file(path):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    os.fchmod(descriptor, 0o600)
    return os.fdopen(descriptor, "wb")


def copy_sources(pinned, working):
    for role, suffix in SUFFIXES.items():
        item = pinned[role]
        if item is None:
            continue
        stream = item["stream"]
        stream.seek(0)
        digest = hashlib.sha256()
        remaining = item["bytes"]
        with private_file(working / ("source.sqlite" + suffix)) as copied:
            while remaining:
                chunk = stream.read(min(CHUNK_BYTES, remaining))
                if not chunk:
                    raise SnapshotError("The frozen source changed during acquisition.")
                copied.write(chunk)
                digest.update(chunk)
                remaining -= len(chunk)
            copied.flush()
            os.fsync(copied.fileno())
        if stream.read(1) or digest.hexdigest() != item["sha256"] or identity(os.fstat(stream.fileno())) != item["identity"]:
            raise SnapshotError("The frozen source changed during acquisition.")


def integrity(connection):
    cursor = connection.execute("PRAGMA integrity_check")
    try:
        if cursor.fetchone() != ("ok",) or cursor.fetchone() is not None:
            raise SnapshotError("The copied database did not pass integrity verification.")
    finally:
        cursor.close()


def quote_identifier(value):
    return '"' + value.replace('"', '""') + '"'


def recover_copy(working, maximum):
    source = working / "source.sqlite"
    destination = working / "standalone.sqlite"
    with private_file(destination):
        pass
    with contextlib.closing(sqlite3.connect(str(source), timeout=0)) as copied:
        page_size = copied.execute("PRAGMA page_size").fetchone()[0]
        pages = copied.execute("PRAGMA page_count").fetchone()[0]
        if pages <= 0 or page_size <= 0 or pages * page_size > maximum:
            raise SnapshotError("The copied database exceeds the acquisition byte limit.")
        integrity(copied)  # SQLite may recover only this owned private copy.
        with contextlib.closing(sqlite3.connect(str(destination), timeout=0)) as standalone:
            def progress(status, remaining, total):
                if status not in (sqlite3.SQLITE_OK, sqlite3.SQLITE_DONE) or total * page_size > maximum:
                    raise SnapshotError("The copied database backup could not be completed within its bounds.")
            copied.backup(standalone, pages=256, progress=progress, sleep=0)
            mode = standalone.execute("PRAGMA journal_mode=DELETE").fetchone()
            if mode != ("delete",):
                raise SnapshotError("The standalone database journal mode could not be finalized.")
            standalone.commit()
            integrity(standalone)
            tables = [row[0] for row in standalone.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT GLOB 'sqlite_*'")]
            row_count = 0
            for name in tables:
                row_count += standalone.execute("SELECT count(*) FROM " + quote_identifier(name)).fetchone()[0]
    for suffix in ("-wal", "-shm", "-journal"):
        if Path(str(destination) + suffix).exists():
            raise SnapshotError("The finalized database still depends on a SQLite sidecar.")
    info = destination.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_size > maximum:
        raise SnapshotError("The standalone database exceeds the acquisition byte limit.")
    with destination.open("rb") as stream:
        digest = hash_stream(stream, info.st_size)
    os.chmod(destination, 0o600)
    with destination.open("rb") as stream:
        os.fsync(stream.fileno())
    return destination, {"sha256": digest, "bytes": info.st_size}, {"tables": len(tables), "rows": row_count}


def sync_directory(path):
    descriptor = os.open(path, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def acquire(args):
    if not args.source_frozen:
        raise SnapshotError("An explicit --source-frozen operator assertion is required.")
    if args.max_bytes <= 0:
        raise SnapshotError("The acquisition byte limit must be positive.")
    source = checked_path(args.source)
    output = checked_path(args.output_dir, missing_final=True)
    if output.exists():
        raise SnapshotError("The private output directory must be new; overwriting is refused.")
    created = False
    working = None
    published = []
    try:
        with contextlib.ExitStack() as stack:
            pinned = pin_sources(source, stack, args.max_bytes)
            output.mkdir(mode=0o700)
            created = True
            os.chmod(output, 0o700)
            sync_directory(output.parent)
            working = Path(tempfile.mkdtemp(prefix=".working-", dir=output))
            os.chmod(working, 0o700)
            copy_sources(pinned, working)
            snapshot, evidence, counts = recover_copy(working, args.max_bytes)
            receipt = {
                "receipt_version": 1,
                "source_freeze": "operator-asserted-not-independently-verified",
                "source_verification": "original-file-identities-and-bytes-unchanged",
                "snapshot": evidence,
                "counts": counts,
                "sources": {role: {"present": item is not None,
                                     **({"sha256": item["sha256"], "bytes": item["bytes"]} if item else {})}
                            for role, item in pinned.items()},
            }
            pending_receipt = working / "receipt.json"
            with private_file(pending_receipt) as stream:
                stream.write((json.dumps(receipt, sort_keys=True, indent=2) + "\n").encode("utf-8"))
                stream.flush()
                os.fsync(stream.fileno())
            verify_sources(pinned)
            # link is atomic and refuses an unexpected final name. Receipt is
            # published last; neither final artifact can overwrite a source.
            for pending, name in ((snapshot, "snapshot.sqlite"), (pending_receipt, "receipt.json")):
                final = output / name
                os.link(pending, final, follow_symlinks=False)
                published.append(final)
                # Make the snapshot name durable before publishing its receipt.
                sync_directory(output)
        shutil.rmtree(working)
        working = None
        sync_directory(output)
    except BaseException:
        # The directory was created exclusively by us. Never recurse through a
        # caller-supplied existing directory or remove any original source file.
        for path in reversed(published):
            try:
                path.unlink()
            except FileNotFoundError:
                pass
        if working is not None:
            shutil.rmtree(working, ignore_errors=True)
        if created:
            try:
                output.rmdir()
            except OSError:
                pass
        raise


def main(argv=None):
    parser = SafeParser(description=__doc__)
    parser.add_argument("--source", required=True, help="Explicit frozen original SQLite database path.")
    parser.add_argument("--output-dir", required=True, help="New private output directory; existing paths are refused.")
    parser.add_argument("--source-frozen", action="store_true", help="Assert externally verified source write freeze; the script cannot prove it.")
    parser.add_argument("--max-bytes", type=int, default=DEFAULT_MAX_BYTES, help="Maximum aggregate original bytes and standalone size (default 1 GiB).")
    try:
        acquire(parser.parse_args(argv))
    except SnapshotError as error:
        print(str(error), file=sys.stderr)
        return 1
    except (Exception, KeyboardInterrupt):
        print("Snapshot acquisition failed; inspect source and destination privately.", file=sys.stderr)
        return 1
    print("Private standalone snapshot created; source freeze remains an operator assertion.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
