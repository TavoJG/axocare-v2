# Pi Monitoring Service

The dedicated Pi 4 application runs independent acquisition, persistence,
maintenance, alert evaluation and notification workers. It serves an embedded
read-only dashboard and API. The camera is a separate process/service.

## Local-only behavior

The selected deploy/pi.example.yaml explicitly sets upload_enabled: false and
alerts_enabled: true. The Pi needs a private Pushover credential file, but no
remote ingestion URL or device token. New observations and minute summaries are
committed without outbound rows. Existing pending remote records/batches remain
preserved by local-only maintenance; they are not synthetic successes.

For backwards compatibility, configurations omitting upload_enabled retain the
old remote-enabled default. Explicitly choose the new example for this topology.
Legacy HTTPS synchronization remains tested and available only when enabled; AWS
receiver implementation is a documentation TODO.

## Runtime guarantees

- Water and ambient acquisition every ten seconds with independent failures and
  bounded hardware calls; Shelly power every five seconds and energy every minute.
- Explicit sensor identities and no relay/chiller control. Missing metrics are
  invalid, not fabricated values. Power activity remains unknown.
- Two coherent synchronized clock checks establish UTC trust. Unknown-UTC samples
  remain stored without entering time-based history/aggregation.
- SQLite WAL, FULL synchronization, one controlled connection and transactional
  sample/metric/summary writes. Additive checksummed migration v2 adds summaries,
  alert state, incidents, notification intents and media usage support; v1 samples
  remain intact and their known-UTC summaries are backfilled on migration.
- Raw history is retained thirty days and summaries/energy intervals one year.
  Indexed reads have bounded spans/point limits and deadlines. Counter differences
  never cross resets/boot epochs or gaps over ninety seconds.
- Local alert evaluation consumes current-boot samples in order. Gaps, invalid
  evidence and uncertain clock reset pending temperature continuity. Firing
  incidents survive restart and cannot recover from old evidence.
- Pushover delivery has a separate timeout/retry worker and durable acceptance
  bookkeeping. Sampling never waits for provider HTTP calls.
- Camera device access is absent from this unit. Separate camera CPU/memory limits
  require actual hardware validation; budgets are not proof of suitability.

## Interfaces

Public reads are /api/v1/current, /api/v1/history and /api/v1/incidents. Root/static
assets serve the dashboard. Internal health remains loopback-only and must not be
proxied publicly. Camera routes are specified in YAML but handled by the separate
loopback camera service. Legacy device ingestion/upload paths are not served.

Use -check-config for strict YAML/path/credential validation, -sqlite-smoke for a
new disposable store, -backup for a new consistent snapshot, and -maintenance for
private notification suppression up to two hours. Configuration and command
examples are in [operations](operations.md).

## Verification

Run make check and make build with the pinned Go toolchain and API Python
requirements. This runs meaningful local-mode, migration, aggregation, alert,
media, operations and legacy uploader tests. Run the ARM64 build script with the
actual pinned compiler/sysroot; then execute the SQLite smoke test, sensor/camera
commissioning and 24-hour soak on the actual Pi. The development host test suite
does not certify that hardware.
