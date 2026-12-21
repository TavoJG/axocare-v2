"""Offline verification for DDNS and backup lifecycle behavior."""
import importlib.util
import io
import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import unittest
from unittest.mock import patch


def module(filename, name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


ddns = module("ddns.py", "ddns")
backups = module("backup-pi.py", "backups")


class Opener:
    def __init__(self, hostname="axocare.example.com", current="1.1.1.1", success=True):
        self.requests = []
        self.hostname = hostname
        self.current = current
        self.success = success

    def open(self, request, timeout):
        self.requests.append(request)
        if isinstance(request, str):
            return io.BytesIO(b"8.8.8.8")
        if request.get_method() == "PATCH":
            result = json.loads(request.data)
        else:
            result = {"name": self.hostname, "type": "A", "content": self.current, "proxied": False}
        return io.BytesIO(json.dumps({"success": self.success, "result": result}).encode())


class OperationsTests(unittest.TestCase):
    def test_ddns_updates_exact_record_without_proxy(self):
        config = {"zone_id": "a" * 32, "record_id": "b" * 32, "hostname": "axocare.example.com"}
        opener = Opener()
        self.assertTrue(ddns.update(config, "private-token", opener))
        self.assertEqual(len(opener.requests), 3)
        payload = json.loads(opener.requests[-1].data)
        self.assertFalse(payload["proxied"])
        self.assertEqual(payload["content"], "8.8.8.8")
        self.assertFalse(ddns.update(config, "private-token", Opener(current="8.8.8.8")))
        with self.assertRaises(ValueError):
            ddns.update(config, "private-token", Opener(hostname="unrelated.example"))
        with self.assertRaises(ValueError):
            ddns.update(config, "private-token", Opener(success=False))

    def test_private_token_permissions(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, "token")
            path.write_text("private-token")
            path.chmod(0o600)
            self.assertEqual(ddns.private_token(path), "private-token")
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                ddns.private_token(path)

    def test_backup_rotation_requires_verified_success(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "source.db"
            with sqlite3.connect(source) as connection:
                connection.execute("CREATE TABLE schema_migrations(version INTEGER)")
                connection.execute("INSERT INTO schema_migrations VALUES(2)")
            data = source.read_bytes()

            def runner(command, stdout, **kwargs):
                self.assertEqual(command[-1], "/usr/local/libexec/axocare-backup-export")
                stdout.write(data)

            destination = root / "backups"
            with patch.object(backups.shutil, "disk_usage", return_value=type("Space", (), {"free": 8 << 30})()):
                for _ in range(6):
                    backups.backup("private-pi", destination, runner)
                self.assertEqual(len(list(destination.glob("pi-*.db"))), 4)
                self.assertEqual(len(list(destination.glob("pi-*.json"))), 4)
                before = sorted(p.name for p in destination.glob("pi-*"))

                def failed(command, stdout, **kwargs):
                    stdout.write(b"partial")
                    raise subprocess.CalledProcessError(1, command)

                with self.assertRaises(subprocess.CalledProcessError):
                    backups.backup("private-pi", destination, failed)
                self.assertEqual(before, sorted(p.name for p in destination.glob("pi-*")))
                with self.assertRaises(sqlite3.DatabaseError):
                    backups.backup("private-pi", destination, lambda command, stdout, **kw: stdout.write(b"invalid database"))
                self.assertEqual(before, sorted(p.name for p in destination.glob("pi-*")))
                self.assertFalse(list(destination.glob(".pending-*")))


if __name__ == "__main__":
    unittest.main()
