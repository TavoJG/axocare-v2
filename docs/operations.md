# Pi 4 Deployment and Acceptance

Updated: 2026-12-20. The source and templates are implemented; the following are
operator instructions, not deployment actions already performed.

## 1. Inventory and build

Use the dedicated Pi 4 Model B, the V1 USB webcam, DS18B20 and AHT20/BMP280
ambient module. Shelly is deferred in the current installation.
Record RAM, microSD/storage, free space, PSU/USB power, cooling and actual UPS
coverage/runtime. Check [sensor wiring](sensor-wiring.md) with power disconnected.

Select Raspberry Pi OS Lite 64-bit and record its image URL/checksum in
build/manifest.yaml. On an off-device build host, provide a matching AArch64 C
compiler and sysroot; SQLite requires CGO. Record compiler/sysroot identity and
checksums. The existing ARMv6 script is a legacy reference only.

```sh
AXO_CC=/opt/aarch64/bin/aarch64-linux-gnu-gcc \
AXO_SYSROOT=/opt/axocare/pi4-sysroot \
AXO_RELEASE=v0.2.0 \
./build/pi4-arm64.sh
```

Inspect ELF architecture, loader and library versions. Run the disposable smoke
check on the actual Pi before installation:

```sh
./axocare-pi -sqlite-smoke /tmp/axocare-new-smoke.db
```

The path must not exist. The test verifies migration, atomic persistence, read,
close/reopen and SQLite integrity. No sensor or remote service is contacted.

## 2. Provision accounts and configuration

Create three service accounts: axocare (supplementary i2c), axocare-camera
(supplementary video), and axocare-ddns. Install the two compiled binaries in
/usr/local/bin and the corresponding systemd units from deploy/. Review host-wide
journald limits before installing deploy/journald-axocare.conf.

Create /etc/axocare root-owned, non-writable by service accounts. Install files with
mode 0640 and their corresponding service group:

- pi.yaml from deploy/pi.example.yaml; replace device/sensor identity and Shelly
  origin if Shelly is enabled later. Keep shelly_enabled: false and set
  upload_enabled: false explicitly. No remote receiver/token is needed.
- camera.yaml from deploy/camera.example.yaml; use the verified USB device path.
- ddns.json from deploy/ddns.example.json; use the existing A-record ID and zone.

Store actual Pushover application/user keys in pushover.json, owned by axocare,
mode 0400. Each key must be the provider's thirty-character value; the example is
an intentionally invalid placeholder. Store the narrowly scoped Cloudflare DNS
edit token in ddns.token, owned by axocare-ddns, mode 0400. Pushover credentials
are never supplied to nginx, the camera service or the dashboard.

Shelly is explicitly excluded with shelly_enabled: false; do not configure a
placeholder address or emit missing-Shelly alerts. Commission sensors first with
alerts_enabled: false. Confirm explicit water ID,
I2C chip identities/addresses, CRC/error behavior and actual Shelly read-only RPC
responses. Then enable local alerts with provisioned Pushover keys. Sensor
calibration remains zero and chiller activity remains unknown.

Validate configurations before enabling services:

```sh
sudo -u axocare axocare-pi -config /etc/axocare/pi.yaml -check-config
sudo -u axocare-camera axocare-camera -config /etc/axocare/camera.yaml -check-config
sudo -u axocare-ddns python3 /usr/local/libexec/axocare-ddns.py --check-config
```

Install scripts/ddns.py as /usr/local/libexec/axocare-ddns.py. Install the DDNS unit
and timer. Existing configurations lacking upload_enabled preserve legacy remote
enabled behavior; explicitly choose the new local mode rather than relying on
that compatibility default. Existing queued records remain preserved and consume
space; do not acknowledge or erase them to make a dashboard look healthy.

## 3. USB commissioning

Install FFmpeg and v4l-utils on the Pi. Run v4l2-ctl --list-devices and
v4l2-ctl --device=/dev/video0 --list-formats-ext, replacing the device as observed.
Check /dev/v4l/by-id and record its matching real device. Update both camera.yaml
and DeviceAllow in axocare-camera.service. The video group must have access.

Validate the selected encoder using the target OS FFmpeg build. Default libx264
needs no additional device; h264_v4l2m2m needs explicit verified encoder device
access. Native stream copy is permitted only for verified H.264 input with usable
keyframe timing. Measure CPU, temperature and acquisition timing at the selected
640 x 480 / 5 fps starting profile.

The camera uses separate state/runtime paths and a persistent monthly usage DB.
Do not erase that DB to restart capture: doing so resets the traffic budget.

## 4. Public HTTPS and DDNS

The hostname `axocare.example.com` is a documentation placeholder. Replace it in
both application configurations, nginx templates, certificate commands and DDNS
configuration with the deployment hostname. Record actual network addresses,
hardware identities and private provisioning details outside the repository.

Reserve the Pi's LAN address. Configure the existing Cloudflare A record as
DNS-only, with no AAAA record until IPv6 reachability and filtering are verified.
Run the DDNS script and enable its timer after checking the exact hostname/record
binding. The updater discovers a global IPv4 address over HTTPS, verifies the
existing record and applies a DNS-only PATCH only when necessary.

Forward TCP 80 and 443 to nginx on the Pi. Port 80 serves only ACME challenges and
HTTPS redirects. Keep 8080, 8081, SSH, internal health and sensors private. Review
router/host IPv6 rules as well as IPv4. Public IP ownership alone is not proof of
working external access; test from a separate network.

Install nginx/Certbot. Start with deploy/nginx-bootstrap.conf and the challenge
webroot /var/lib/letsencrypt. Issue the certificate using the operator's real
account details:

```sh
sudo certbot certonly --webroot -w /var/lib/letsencrypt -d axocare.example.com
```

Replace the bootstrap file with deploy/nginx-axocare.conf, remove conflicting
distribution default sites, and run nginx -t before reload. Do not enable the
bootstrap and final files together. Enable the distribution Certbot renewal timer
and a successful-renewal deploy hook that reloads nginx. Verify certbot renew
--dry-run and the actual public chain. No certificate was issued by this change.

nginx overwrites X-Real-IP for loopback backends and removes arbitrary forwarded
addresses. Only the camera backend trusts that header from a loopback peer. It
exposes only specified public API/static/session/media paths; /internal/health and
legacy device ingestion/uploads are not routed publicly.

## 5. Local alerts and maintenance

The Pi evaluates temperature continuity, component availability, storage pressure
and clock health using durable incident state and notification intents. A separate
worker sends Pushover, validates both HTTP status and provider status, retries
failures and schedules reminders from accepted sends. Restart resets pending
continuity; firing incidents remain open through uncertainty. Pushover timeouts
can lead to duplicate delivery after retry.

Use private operator access for bounded notification suppression:

```sh
sudo -u axocare axocare-pi -config /etc/axocare/pi.yaml -maintenance 30m
sudo -u axocare axocare-pi -config /etc/axocare/pi.yaml -maintenance 0s
```

Maximum suppression is two hours. Incidents are still evaluated and recorded;
delivery resumes automatically. A Pi/internet outage cannot independently notify
the owner while AWS is on standby. A database that cannot persist an incident
also prevents a durable new notification until writes recover; inspect service
logs and internal health during storage-failure acceptance.

## 6. Backups and restore

Install deploy/axocare-backup-export at /usr/local/libexec/axocare-backup-export
(root-owned/executable). Use a restricted private SSH key/account able to run that
fixed command as axocare; the existing private LAN/subnet-router path can reach
this dedicated Pi. Do not forward public SSH or add a backup HTTP endpoint.

On the development server, use scripts/backup-pi.py with an SSH alias and absolute
backup destination. Default scheduling remains Sunday 03:00 UTC,
with four successful snapshots. See [backup instructions](backups.md) for integrity,
retention, retries and isolated restoration.

## 7. Acceptance record

Keep checks timestamped with release/image/compiler hashes and operator identity:

- Sensors/Shelly: independent failures, exact devices, units, polling cadence,
  unknown activity and zero correction.
- Clock/storage: uncertain boot, NTP trust, clock jumps, interrupted writes,
  pressure/retention, legacy queue preservation and clean reopen.
- Alerts: boundaries/durations, reminder/recovery, missing sensors, maintenance,
  provider failure and one explicitly authorized real Pushover test.
- Camera: startup, five viewers, sixth rejection, expiry, unplug/replug, stale media,
  restart, persistent budget exhaustion and hidden/paused viewer behavior.
- Network: public DNS/IP changes, firewall, TLS renewal, unavailable internet,
  stale dashboard, and continued local acquisition without a remote receiver.
- Operations: power/UPS restart and isolated backup restoration.
- Soak: 24 hours of acquisition including at least one hour with five video viewers;
  no acquisition schedule misses attributable to camera work, no unbounded growth.

AWS remains a [documentation TODO](external-monitoring.md#todo-resume-aws-external-monitoring).
No cloud account or production host changes are implied by software test success.
