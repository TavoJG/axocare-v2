#!/usr/bin/env python3
"""Fetch and verify a Pi snapshot over private SSH; retain four successful copies."""
import argparse
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import tempfile


def backup(host, destination, runner=subprocess.run):
    if host.startswith("-") or any(c.isspace() for c in host):
        raise ValueError("Invalid SSH host alias")
    destination = Path(destination)
    destination.mkdir(mode=0o700, parents=True, exist_ok=True)
    with (destination / ".backup.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if shutil.disk_usage(destination).free < 2 << 30:
            raise ValueError("Insufficient backup staging space")
        temporary = None
        try:
            with tempfile.NamedTemporaryFile(dir=destination, prefix=".pending-", delete=False) as out:
                temporary = Path(out.name)
                runner(["ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15",
                        host, "/usr/local/libexec/axocare-backup-export"],
                       stdout=out, stdin=subprocess.DEVNULL, check=True, timeout=1800)
                out.flush()
                os.fsync(out.fileno())
            with sqlite3.connect(temporary.as_uri() + "?mode=ro", uri=True) as connection:
                if connection.execute("PRAGMA integrity_check").fetchone()[0] != "ok":
                    raise ValueError("Snapshot integrity check failed")
                schema = connection.execute("SELECT MAX(version) FROM schema_migrations").fetchone()[0]
            with temporary.open("rb") as source:
                digest = hashlib.file_digest(source, "sha256").hexdigest()
            name = "pi-" + datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
            final = destination / (name + ".db")
            metadata = destination / (name + ".json")
            manifest = {"sha256": digest, "schema_version": schema, "bytes": temporary.stat().st_size}
            # A snapshot is eligible for rotation only after both files are published.
            os.replace(temporary, final)
            temporary = None
            descriptor = os.open(metadata, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            with os.fdopen(descriptor, "w") as out:
                json.dump(manifest, out)
                out.write("\n")
                out.flush()
                os.fsync(out.fileno())
            copies = sorted(p for p in destination.glob("pi-*.json") if p.with_suffix(".db").exists())
            for old in copies[:-4]:
                old.with_suffix(".db").unlink()
                old.unlink()
            return final
        finally:
            if temporary is not None:
                temporary.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host", help="Private SSH alias for the restricted Pi backup account")
    parser.add_argument("destination", type=lambda p: str(Path(p).resolve()))
    args = parser.parse_args()
    try:
        print(backup(args.host, args.destination))
    except Exception:
        raise SystemExit("Backup failed; retained successful copies were not rotated") from None


if __name__ == "__main__":
    main()
