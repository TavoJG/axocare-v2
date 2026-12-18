# Deployment, Recovery, and Commissioning Design

Status: Architecture/operations design. Local Pi configuration, systemd, and build
templates now exist; see the [Pi service guide](pi-module.md). Hardware gates and
all remote deployment remain pending. No installation, wiring, DNS, or cloud
provisioning has been performed.

## Runtime inventory

| Host | Selected/default deployment |
| --- | --- |
| Pi Zero W 1.1 | Raspberry Pi OS Lite 32-bit; one Go acquisition/API/uploader process and independently supervised camera agent/capture child |
| DigitalOcean | Default 1 GiB Basic Regular amd64 Droplet in NYC3, Ubuntu 24.04 LTS; Go remote service, SQLite, nginx, Certbot, FFmpeg remuxing, Tailscale |
| Pi 4 | Existing DNS and Tailscale subnet routing; no new aquarium process required |
| Development server | Existing host; weekly consistent DB snapshot transfer and verification through Tailscale; keep four successful copies |

The VPS default is USD 6/month before tax, no provider backups. Region is an
engineering default and may be changed for account availability. Pin OS image
checksum and dependency versions in the deployment manifest during implementation.
For the Pi, use the official compatible 32-bit Lite image; the currently listed
Trixie image supports all models, but sensor/camera acceptance on the original
Zero remains mandatory. The Pi is ARMv6; the VPS is amd64.

Use Go `database/sql` with `mattn/go-sqlite3` as the driver target on both hosts.
This requires CGO and a C compiler for building. Produce Pi artifacts off-device
using an ARMv6-compatible compiler and Raspberry Pi OS sysroot; do not copy an
ARMv7-oriented cross-build example unchanged. First implementation gate is a
real-Zero executable that opens, migrates, writes, and recovers SQLite. If that
gate fails, resolve the toolchain before implementing endpoint behavior; do not
silently change hardware or select an unverified pure-Go driver.

Run production processes under dedicated non-root service accounts and systemd.
Allow the acquisition process only the required 1-Wire/I2C devices and its data
directory. Keep camera capture isolated and lower priority. The remote application
listens on loopback; nginx is the public HTTP boundary. Avoid Docker, Redis,
PostgreSQL, an MQTT broker, or build toolchains in the Pi runtime.

## Hardware connection plan

Follow the [sensor wiring and verification guide](sensor-wiring.md) for pin tables,
pull-up placement, interface activation, and nonfatal ambient-sensor failures.

- Water: pin the configured DS18B20 ID, not the first randomly detected sensor.
  Proposed standard 3.3 V, non-parasitic wiring is physical pin 1 to VDD, physical
  pin 6 to ground, physical pin 7 / BCM4 to data, and a 4.7 kOhm pull-up between
  data and 3.3 V. Verify probe wire identity and any existing pull-up from actual
  module documentation before connecting; wire color is not a specification.
- Ambient: physical pin 1 / 3.3 V, pin 6 / ground, pin 3 / BCM2 SDA, pin 5 / BCM3
  SCL. Verify the actual module's supply and logic ratings, pull-ups, AHT20 address
  0x38, and BMP280 address 0x76 or 0x77 during commissioning; default BMP280 0x77.
- Camera: OV5647 on CSI with its verified Zero-compatible cable. Do not assume
  compatibility from the product title alone or use the USB camera code path.
- Shelly: measure the chiller's AC input only. Match the exact Shelly manual,
  supply rating, and load nameplate before an appropriately qualified installer
  connects mains wiring. This document does not invent terminal mappings from
  the Amazon photo. No relay wiring or control GPIO is part of V1.
- UPS: inventory whether the Pi Zero, Pi 4/DNS, Wi-Fi AP/router, upstream modem,
  and chiller are covered, then measure runtime. Do not claim chiller backup from
  the owner's general confirmation of UPS support.

## Network, DNS, and certificates

Create DNS-only A/AAAA records for `axocare.jigo.dev` pointing to the VPS. Publish
AAAA only when IPv6 routing/firewall behavior is verified. No Cloudflare proxy,
Tunnel, Stream, or Cloudflare API token is required by the chosen design.

Use nginx with Let's Encrypt via Certbot HTTP-01. Permit public TCP 80 for ACME
and redirect other HTTP to HTTPS; serve public application traffic on TCP 443.
Test renewal with the CA staging/dry-run facility and reload nginx on successful
renewal. Keep private health/administration off the public route allowlist. Use
the actual connection IP, discard untrusted forwarded-IP headers, and never trust
`CF-Connecting-IP` on direct DNS-only requests.

Use Tailscale for VPS SSH/backup administration; limit subnet access to necessary
home devices rather than the entire LAN. The Pi uploader connects to public HTTPS
and does not need Tailscale installed. Keep VPS public DNS/Pushover independent
of home DNS. Verify the Pi's resolver behavior if the Pi 4 fails.

## Application defaults and secrets

Load a versioned configuration file on each host. Require device identity, explicit
sensor ID/addresses, acquisition intervals, DB path, upload URL, thresholds,
retention/budgets, and local bind address. Local diagnostic API defaults to
127.0.0.1:8080 and is reachable through an SSH tunnel over existing LAN/Tailscale
access; optional LAN binding must be explicitly firewall-restricted. VPS Go also
binds loopback on its own host. Share public-read schemas, not process state.

Store the Pi ingestion/camera credential in root/service-readable files, never
in Git, query strings, logs, or the dashboard bundle. Use a 256-bit random opaque
token mapped to the provisioned device on the VPS. Rotate by temporarily accepting
old and new token hashes, deploy the new Pi secret, observe successful fresh
reports, and retire the old token. Pushover credentials exist only on the VPS.
Cookie-based anonymous camera capabilities are separate from device credentials.

Use SQLite WAL, foreign keys, a single serialized write path per database,
`synchronous=FULL`, and a five-second busy timeout. Bound read transactions and
run checkpoints/pruning incrementally. Migrations run once before accepting
traffic; reject an unknown newer DB schema. Back up before destructive schema
changes. Do not run migrations concurrently from multiple services.

## Recovery procedures

| Failure | Required response |
| --- | --- |
| Sensor/Shelly error | Keep other acquisition paths running; retain invalid sample evidence; notify using the alert matrix |
| Internet/VPS unavailable | Continue local writes, bounded retry, live-first replay after reconnect |
| Pi process restart | systemd restart, new boot UUID, restore durable queue; reset observation continuity |
| Low disk | Stop camera, prune eligible data, honor queue loss accounting; never claim writes succeeded when they failed |
| VPS restart | Restore DB incident/outbox state; invalidate camera sessions; re-evaluate deadlines |
| VPS lost | Recreate host from documented inventory, install matching release, restore verified DB, restore/provision secrets and TLS, reconcile with fresh Pi data before sending old notifications |
| Backup job missed | Preserve four valid copies; log failure on development server; manual inspection in V1 because independent watchdog is deferred |

Weekly backup deployment default is Sunday 03:00 America/Mexico_City. Set cron
timezone explicitly where supported, or translate to the server timezone and
document it. Use a restricted Tailscale SSH snapshot operation, SQLite online
backup, transfer to the development server, checksum/integrity validation, then
rotate to the newest four successful copies. Allow one job at a time, two retries
within one hour, thirty minutes per attempt, and 2 GiB free destination headroom
above the expected snapshot size. Confirm actual free space before enabling.

Initial recovery objective is restore service within four hours of an operator
starting recovery. Backup recovery point can be up to seven days old when jobs
succeed; Pi replay can improve measurement coverage but is not guaranteed to
restore incident state. Perform an isolated restore before launch and quarterly
thereafter. No automated external backup/monitor health service is configured.

## Deployment sequence and acceptance gates

1. Verify image/ARMv6 SQLite and camera dependency support on the actual Pi.
2. Verify 1-Wire and I2C detection and pin identity; preserve thermostat control.
3. Run acquisition and persistence without remote dependencies; test power restart.
4. Configure device identity/credentials, deploy VPS services, DNS, and TLS.
5. Exercise fresh upload, duplicate acknowledgement, outage detection and replay.
6. Validate temperature incidents with injected test telemetry in an isolated
   installation, including boundary and recovery duration; do not heat/cool the
   animal's aquarium to trigger tests.
7. Validate the independent camera workload, video limits, restart cleanup, and
   aggregate budget without missing approved sensor/report schedules.
8. Verify backup transfer and restore, then arm the real installation's silence
   timer and perform one explicit Pushover test.

The commissioning sheet records actual sensor IDs/addresses, wiring sign-off,
Shelly firmware, chiller electrical ratings, UPS coverage/runtime, calibrated
power states, measured camera bitrate/load/latency, OS/build hashes, DNS/TLS,
backup timestamp/checksum, and notification test results. Water calibration is
deferred and activity diagnosis stays disabled until its baseline is verified.

## Sources

- [Raspberry Pi OS images](https://www.raspberrypi.com/software/operating-systems/).
- [Go SQLite driver build requirements](https://github.com/mattn/go-sqlite3).
- [Ubuntu release lifecycle](https://ubuntu.com/about/release-cycle).
- [SQLite consistent backup](https://sqlite.org/backup.html).
- [Raspberry Pi GPIO header](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#gpio).
- [DS18B20 electrical interface](https://www.analog.com/media/en/technical-documentation/data-sheets/ds18b20.pdf).
