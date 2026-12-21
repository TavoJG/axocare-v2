#!/usr/bin/env python3
"""Update one existing DNS-only Cloudflare A record without logging credentials."""
import argparse
import ipaddress
import json
import os
from pathlib import Path
import re
import stat
import urllib.request


def private_token(path):
    with Path(path).open() as source:
        info = os.fstat(source.fileno())
        if (not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) & 0o077
                or info.st_size > 4096):
            raise ValueError("DDNS token must be a private regular file")
        token = source.read(4097).strip()
    if not token or len(token) > 4096 or any(c.isspace() for c in token):
        raise ValueError("Invalid DDNS token")
    return token


def load(path):
    config = json.loads(Path(path).read_text())
    if set(config) != {"zone_id", "record_id", "hostname", "token_file"}:
        raise ValueError("Invalid DDNS configuration fields")
    for field in ("zone_id", "record_id"):
        if not re.fullmatch(r"[0-9a-f]{32}", config[field]):
            raise ValueError("Invalid Cloudflare resource ID")
    if not re.fullmatch(r"(?=.{1,253}$)[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?", config["hostname"]):
        raise ValueError("Invalid hostname")
    if not Path(config["token_file"]).is_absolute():
        raise ValueError("DDNS token path must be absolute")
    return config, private_token(config["token_file"])


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def update(config, token, opener=None):
    opener = opener or urllib.request.build_opener(NoRedirect())
    with opener.open("https://api.ipify.org", timeout=10) as response:
        address = str(ipaddress.IPv4Address(response.read(65).decode().strip()))
    if not ipaddress.ip_address(address).is_global:
        raise ValueError("Public IP discovery did not return a global IPv4 address")
    endpoint = ("https://api.cloudflare.com/client/v4/zones/" + config["zone_id"]
                + "/dns_records/" + config["record_id"])
    headers = {"Authorization": "Bearer " + token, "Content-Type": "application/json"}
    with opener.open(urllib.request.Request(endpoint, headers=headers), timeout=10) as response:
        result = json.loads(response.read(65537))
    record = result.get("result", {})
    if (result.get("success") is not True or record.get("name") != config["hostname"]
            or record.get("type") != "A"):
        raise ValueError("The selected DNS record does not match the configured hostname and type")
    if record.get("content") == address and record.get("proxied") is False:
        return False
    payload = json.dumps({"type": "A", "name": config["hostname"], "content": address,
                          "ttl": 120, "proxied": False}).encode()
    request = urllib.request.Request(endpoint, data=payload, headers=headers, method="PATCH")
    with opener.open(request, timeout=10) as response:
        result = json.loads(response.read(65537))
    updated = result.get("result", {})
    if (result.get("success") is not True or updated.get("name") != config["hostname"]
            or updated.get("type") != "A" or updated.get("content") != address
            or updated.get("proxied") is not False):
        raise ValueError("DNS update was not confirmed")
    return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", default="/etc/axocare/ddns.json")
    parser.add_argument("--check-config", action="store_true")
    args = parser.parse_args()
    try:
        config, token = load(args.config)
        if not args.check_config:
            changed = update(config, token)
            print("DDNS record updated" if changed else "DDNS record unchanged")
    except Exception:
        # urllib exceptions may contain URLs or response details; keep logs sanitized.
        raise SystemExit("DDNS operation failed; verify configuration, credentials and connectivity") from None


if __name__ == "__main__":
    main()
