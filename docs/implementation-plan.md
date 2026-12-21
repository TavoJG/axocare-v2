# Implementation and Acceptance Status

Updated: 2026-12-20. Source adaptation is implemented and verified on the development
host. Deployment and hardware acceptance remain separate pending gates.

## Software deliveries

| Delivery | Result and verification |
| --- | --- |
| Pi 4 target | ARM64/CGO build script, manifest fields and dedicated service templates; real compiler/sysroot gate pending |
| Local-only operation | No receiver/token or uploader worker; no new outbound rows; preserve legacy queue and local history |
| History | Transactional minute summaries, one-year retention, bounded aggregate queries, counter epoch/gap handling |
| Alerts | Local durable incident/notification state, threshold continuity, retries, reminders, recovery and private maintenance |
| Dashboard | Embedded responsive assets, current freshness, selectable history, sanitized incidents and finite live view |
| Camera | Separate on-demand V4L2/FFmpeg HLS supervisor, cookie leases, limits, stale-media rejection and persistent budget |
| Public edge | nginx bootstrap/final HTTPS templates, DNS-only DDNS updater/timer, explicit allowed public routes |
| Backups | Online SQLite snapshot command, restricted export and development-server verification/four-copy rotation |
| AWS | Explicitly deferred; keep external monitoring and alert-ownership cutover as documentation TODO |

## Required software checks

Update OpenAPI YAML before implementing changed endpoints. Validate references and
examples. Run happy-path unit tests and edge cases for each component, including:

- Local-only saves without credentials/backlog, preservation of legacy queued data,
  migrations, SQLite rollback and reopen.
- Aggregate weighting, missing coverage, raw/aggregate bounds, energy resets/gaps
  and summaries independent of raw retention.
- Exact temperature boundaries, continuity gaps, invalid/old boot observations,
  missing sensors, restarts, maintenance, provider failures and reminder timing.
- Origin enforcement, leases/hard expiry, sixth viewer, stale generation/media,
  persistent monthly budget and capture lifetime/reaping.
- DDNS exact-record verification, DNS-only updates and private credential handling.
- Consistent backups, integrity failure, interrupted transfer and four-copy rotation
  only after verified replacement.

make check runs API validation, Python operations tests, Go vet/race tests and
pre-commit hooks. Include new files in hooks before their first commit. Run the
front-end JavaScript syntax checks and a browser layout review as well.

## Pending production gates

Record the actual Pi OS/image/compiler/sysroot/artifact identity and ARM64 SQLite
smoke results; sensor and Shelly commissioning; camera USB formats/encoder/permissions;
RAM/storage/power/UPS and thermal measurements; public DDNS/HTTPS/firewall and renewal;
real authorized Pushover delivery; consistent backup and isolated restore.

Complete a 24-hour acquisition soak including at least one hour of camera demand
with five viewers. Require no camera-caused schedule misses, no unbounded growth,
correct stale display and local alert recovery after network/process failures.
Independent Pi/internet outage notification is unavailable until the deferred AWS
monitor is implemented. See [the deployment runbook](operations.md).
