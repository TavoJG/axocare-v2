# Pi 4 Commissioning Record

This public record describes verified behavior without identifying the operator,
network, deployment hostname or individual devices. Keep IP addresses, MAC
addresses, sensor IDs, USB serial numbers, credentials, private build paths and
operational logs in an access-controlled deployment record outside this repository.
Example domains and addresses elsewhere in the repository are placeholders.

## Verified platform and acquisition

- Dedicated Raspberry Pi 4 Model B with a 64-bit Raspberry Pi OS installation.
- Approximately 2 GiB RAM and a 32 GiB system card.
- Native Linux ARM64 builds using the pinned Go version and the installed GCC.
  Artifact and public toolchain hashes are recorded in build/manifest.yaml.
- SQLite write/read/reopen smoke test and native component tests passed.
- DS18B20 water acquisition returned valid CRC-checked readings.
- AHT20/BMP280 acquisition returned valid temperature, humidity and pressure.
- NTP synchronization was confirmed; sensor calibration remains unverified.
- Shelly is explicitly disabled. Power readings are unavailable, missing-Shelly
  notifications are suppressed and the dashboard hides the power card.

## Camera

The generic UVC webcam advertises MJPEG and YUYV, without native H.264. A real
single-viewer test verified on-demand capture, an authenticated HLS playlist and
segments, and libx264 H.264 output at 640 x 480 and 5 fps. Production configuration
uses the installation's privately recorded stable V4L2 device path. Camera service
status returns to idle when no viewing session is active.

Multi-viewer load, physical disconnect/reconnect and long-running stability
acceptance remain pending. Unit tests using synthetic inputs do not replace these
hardware checks.

## Public access and DDNS

- nginx serves the public dashboard and permitted API/media routes; application
  backends bind to loopback.
- HTTP redirects to HTTPS. Hostname and certificate-chain verification succeeded
  through local DNS and the public IPv4 address from the home network.
- The operator confirmed access from an external network.
- Certificate issuance and renewal dry-run succeeded; the renewal timer is active.
- An existing internal reverse proxy uses DNS-01 certificate renewal and remains
  internal. Only the application hostname's local DNS override was changed.
- The DDNS service and timer completed successfully against the existing DNS-only
  A record. The timer is enabled with a five-minute interval. Public DNS matched
  discovered IPv4; no actual WAN address change was forced.
- Cloudflare credentials are stored outside the repository in a private file
  owned by the dedicated DDNS service account, mode 0400. Its configuration is
  root-owned and service-group-readable, mode 0640.

## Pushover

The operator reported successful private credential provisioning, account/device
validation, a clearly labeled setup notification and alert activation. Follow-up
inspection confirmed the service restarted successfully, credentials are owned by
the acquisition service account with mode 0400, and no credential/delivery errors
appeared in the inspected journal. The incidents endpoint returned an empty list.

The root-managed activation setting was not directly readable by the SSH account;
activation is based on the operator's successful execution of the provided commands.
No real sensor fault or temperature threshold crossing was induced for this check.
Temporary interactive provisioning helpers are installation-specific and are not
part of the public deployment interface.

Current rules are documented in docs/alerts.md. They include high/low water
temperature, unavailable water/ambient observations, durable retries, reminders and
fresh-evidence recovery notifications. Shelly notifications remain disabled.

## Remaining acceptance gates

- Reproducible OS image and complete build/toolchain provenance.
- Sensor calibration and extended acquisition validation.
- Multi-viewer, reconnect and sustained camera operation.
- Backup export/restore validation and private credential recovery.
- Power/UPS checks and a 24-hour soak.

AWS monitoring remains a TODO. There is no independent alert when the Pi or its
internet connection is unavailable. This record is not full production acceptance.
