# Implementation and Acceptance Plan

Status: Local Pi acquisition, persistence, diagnostics, and synchronization are
implemented with tests and deployment templates. Hardware acceptance remains
pending. Remote ingestion, alerts, dashboard, camera, and backups remain planned.
See the [Pi service guide](pi-module.md) for the implementation and open gates.

## Phases

| Phase | Deliverable | Gate |
| --- | --- | --- |
| 1. Target feasibility | Pinned OS/build manifest, ARMv6 executable, SQLite driver/toolchain, sensor and CSI capture compatibility | Real Pi boots and performs write/read/restart recovery without illegal instructions or missing libraries |
| 2. Local acquisition | Go sensor/Shelly adapters, SQLite migrations, durable queue, local API | Independent acquisition failures, reboot, and storage errors preserve correct evidence and isolation |
| 3. Remote ingestion | Go VPS API and DB, immutable batches/acknowledgements, bounded replay | OpenAPI conformance, durable acceptance, deduplication and freshness separation |
| 4. Alerts | Persisted state machine and notification worker | Approved boundaries/durations, replay suppression, restart and delivery failure tests |
| 5. Dashboard/public edge | Built frontend, nginx/Certbot configuration, DNS-only, bounded reads | Anonymous reads, authenticated ingestion, real IP limits, query budgets, stale indication |
| 6. Camera | Separate capture supervision, H.264 upload/HLS relay, anonymous viewer leases | Five-viewer sharing, five-minute expiry, no measurement interference, bounded media/traffic |
| 7. Operations | Weekly external backup, restore runbook, commissioning record | Isolated restore, credential rotation, power/network restart, notification test |

Do not merge an endpoint implementation before its OpenAPI YAML is updated.
Implement the local/remote domains separately even when sharing Go packages.
Build frontend assets off-device. Dependency and patch versions are pinned in
phase 1 rather than guessed during the documentation session.

## Unit and contract tests required during implementation

- Acquisition happy paths: DS18B20 water; AHT20 room/humidity; BMP280 pressure;
  Shelly power/voltage/current/energy. Edge cases include missing device, CRC/bus
  error, timeout, null metrics, malformed payload, and one adapter failing while
  others continue. Use interfaces/fakes instead of real hardware in unit tests.
- Persistence happy path: atomically stored sample and queue record. Edges:
  disk-full/write failure, busy timeout, corrupt/unsupported migration state,
  unacknowledged record pruning/loss counters, and recovery after interruption.
- Ingestion happy path: authenticated batch committed and acknowledged. Edges:
  equal duplicate, ID/content conflict, invalid credential/device binding, body
  size, cross-array count, malformed number/time, future/stale clock, lost response,
  expired retention, transaction rollback, and quarantine without blocking live data.
- Alert happy path: high/low triggers, reminders, recovery. Edges: exact threshold
  equality, seven readings spanning sixty seconds, 300-second low trigger, invalid
  or missing intermediate sample, boot/clock change, stale/reordered replay, unknown
  temperature during a firing incident, installation/component correlation,
  restart, maintenance expiry, and restore rollback reconciliation.
- Delivery happy path: provider accepts opening/reminder/recovery. Edges: 429,
  5xx, HTTP success with provider error, timeout/uncertain delivery, recovery before
  opening delivery, and queued reminder obsolescence. Never assume exactly-once.
- Query happy path: current values and allowed raw/aggregate history. Edges:
  time bounds, UTC bucket boundaries, weighted averaging, energy epochs and gaps,
  partial coverage, null buckets, point/span limits, and no internal fields leaked.
- Camera happy path: first viewer starts one feed, later viewers share it. Edges:
  sixth viewer, expired lease/hard session, hidden tab, forged/expired cookie,
  cross-origin starts, stale generation, stalled/oversized upload, missing segment,
  reconnect, backend restart, global traffic cap, and measurement reporting priority.
- Backup happy path: verified new snapshot then four-copy rotation. Edges: offline
  development server, overlapping cron, interrupted copy, checksum/integrity failure,
  insufficient space, and no deletion of valid backups before successful replacement.

## Verification and operational criteria

Validate OpenAPI structure and all references, request/response examples, and
cross-field constraints. Run meaningful Go unit tests for every modified service,
contract tests, and `go vet`; use race tests on supported development targets.
Cross-compile for the pinned ARMv6 sysroot and amd64 VPS, then execute hardware
integration checks. Do not rely on successful cross-compilation alone.

At acceptance, run a 24-hour Pi acquisition soak and at least one hour with camera
demand, including five public viewers. Require no schedule misses attributable to
camera work, no unbounded memory/queue growth, and recovery from injected network
loss without duplicate raw readings or old alerts. Record CPU/RAM and Wi-Fi use;
reduce camera bitrate or correct isolation rather than relaxing sensor schedules.

Check nginx limits and client-IP spoofing, certificate renewal, disk pruning,
camera process termination, stale display, UPS runtime and restart, and actual
backup restoration. Do not deploy until these commissioning gates are satisfied.
No independent VPS watchdog is part of V1; retain that accepted limitation in
the operating handover.

Follow the repository pre-commit configuration before any implementation commit.
Validate Markdown/end-of-file formatting and the API specification, run Go tests
and vet, and include newly created files when running hooks before their first
commit. This workspace is already a Git repository.
