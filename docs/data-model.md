# Data Model and Synchronization Rules

Status: V1 implementation specification. Values below are engineering defaults;
changes must update the OpenAPI contract and acceptance criteria together.

## Identity, time, and quality

- Provision one installation identity, `aquarium-1`, and a device credential on
  the Pi and VPS. Bind credentials to that identity; the request cannot select a
  different installation. Keep internal identities out of public responses.
- Generate a new UUID boot identity at process start. Assign a monotonically
  increasing sequence to every acquisition record within that boot, across both
  sensor and power acquisition. Sample UUIDs and payloads remain immutable.
- Store both observation UTC time and process-monotonic uptime. Observation time
  is nullable before clock synchronization. The VPS also records receipt time.
  Sequence numbers establish order within a boot; UUIDs are not time ordering.
- Each metric has a nullable value and quality: `ok`, `error`, or `unavailable`.
  A non-`ok` value is null. Never replace failures with the previous good reading.
  Reject NaN/infinity. One ambient failure does not invalidate water readings.
- Validate humidity within 0 to 100%, nonnegative current/voltage/cumulative
  consumed energy, and positive pressure. Keep signed active power for diagnosis,
  but negative power does not establish the chiller's normal active state.
- Preserve raw water temperature, effective calibrated temperature, calibration
  version, and the zero default offset. Calibration is deferred; both values are
  initially equal. Store future calibration changes as versions, not rewrites.
- A live report must be newly generated, clock-synchronized, no more than sixty
  seconds old at receipt, and no more than five seconds in the future. Older or
  unsynchronized reports may be stored but cannot establish observation freshness
  or temperature continuity. Track authenticated transport receipt separately.
- Compare within-boot observation UTC deltas with monotonic uptime deltas; a
  discrepancy over five seconds resets continuity and marks the clock uncertain
  until two coherent fresh reports establish the new clock relationship.
- Health must still report when clock synchronization or SQLite writes fail;
  use a bounded best-effort in-memory health report in that exceptional case.
  Never acknowledge unpersisted measurements locally as synchronized.

## Logical tables

These are logical table requirements. The Pi implementation combines sensor and
power records in indexed `samples`/`metrics` tables and uses `outbound`/`batches`
for the logical outbound tables. `metadata` holds installation binding, queue
counters, loss totals, and the energy epoch; `loss_ranges` preserves pruning
evidence. The VPS table implementation remains pending.

| Store | Table | Key and contents |
| --- | --- | --- |
| Both | `schema_migrations` | Applied schema version, checksum, application time |
| Both | `sensor_samples` | Sample UUID; installation, boot, sequence, observation/receipt time, uptime, water raw/effective C, room C, relative humidity %, pressure hPa, metric quality, calibration version |
| Both | `power_samples` | Sample UUID; installation, boot, sequence, observation/receipt time, uptime, active W, current A, voltage V, cumulative consumed Wh, quality and energy-counter epoch |
| Pi | `outbound_samples` | Sample UUID, kind, enqueue time, serialized-size accounting, delivery/quarantine state |
| Pi | `outbound_batches` | Immutable batch UUID, canonical payload/hash, member sample IDs, attempts, next attempt, delivery state |
| VPS | `ingestion_batches` | Batch UUID, authenticated installation, canonical payload hash, receipt time, stored acknowledgement |
| VPS | `sample_keys` | Installation/boot/sequence to sample UUID and content hash; retained while raw samples are retained |
| VPS | `minute_summaries` | Installation, UTC minute, metric, calibration/energy epoch, min/max/sum/count, expected count, coverage, first/last value, energy delta and gaps |
| VPS | `device_health` | Last authenticated receipt, last eligible live report, per-component observation times, clock/storage status, backlog and loss counters |
| VPS | `incidents` | Installation/rule key, state, pending start, firing/resolved times, evidence watermarks and recovery timer |
| VPS | `notification_outbox` | Incident/event key, priority, payload, attempts, next attempt, provider result, delivery state |
| VPS | `maintenance_windows` | Expiry, scope, audit reason, creation time; managed privately |
| VPS | `camera_usage` | UTC month, delivered byte count and daily accounting checkpoint; no media |
| Both | `calibrations` | Version, offset, valid-from time, method/reference; initial version `uncalibrated-v1` |

Index readings by installation and observation time, and use unique sample UUID
and installation/boot/sequence constraints. Aggregate queries use indexed minute
ranges. Do not scan the entire raw store for every dashboard request.

## Ingestion transaction and acknowledgement

Use the OpenAPI `TelemetryBatch` schema. Maximum total sensor plus power records
is 500 and decoded JSON is at most 256 KiB. Reject compressed request bodies in
V1 to keep input byte limits unambiguous. Each retry reuses the exact immutable
batch UUID and content; do not refresh its health timestamps in place.

Validate the whole batch before committing any of it. In one remote transaction,
deduplicate/insert samples, update affected summaries, store eligible live health,
and save the batch acknowledgement. Existing equal IDs/content are successful
duplicates; an existing ID with different content is HTTP 409. HTTP 200 returns
all accepted sample IDs, including successful duplicates. No partial success.

The acknowledgement means the records were durably accepted, not that they became
eligible for current alerts. A stale live batch can be accepted as history with
`live_accepted=false`. Replayed data never advances liveness, evaluates past
temperature incidents, or resolves present incidents. Backfill updates summaries
idempotently and does not double-count energy or samples.

Discard replay older than the thirty-day raw window deliberately: HTTP 422 with
`retention_expired` identifies this condition and lists rejected sample IDs. The
Pi records loss accounting, retires only those items, and re-batches the valid
remainder with a new batch ID; do not silently treat expired records as stored. Summaries already
persisted on the VPS remain. One-year history is not a guarantee of recovering
data that never reached the VPS within its raw acceptance window.

Samples with unknown observation UTC are stored with their receipt time but
excluded from time-based public history and continuity. Do not rewrite immutable
samples after NTP synchronization or invent observation times for them. New
clock-valid observations resume normal history and alert evaluation.

Keep batch acknowledgements for 31 days. After that, normal retention rejection
and sample uniqueness prevent old retries from being mistaken for current data.
During restore rollback, sample deduplication and live freshness rules still apply.

## Queue and disk budgets

| Budget | V1 default |
| --- | --- |
| Pi raw readings | 30 days |
| Pi minute summaries | Not required; VPS owns long-term aggregation |
| Unacknowledged queue | 30 days or 2 GiB of unique queued payload, whichever is reached first |
| Pi application database and journals | Soft warning at 6 GiB; application budget 8 GiB |
| Pi free-space reserve | 2 GiB; stop camera first, prune acknowledged old data, then record explicit loss if queue pruning is necessary |
| Pi/VPS logs | 100 MiB per application host, seven-day age cap |
| VPS database and journals | Warn at 8 GiB; reserve 5 GiB filesystem free space for recovery and operations |
| Raw retention, VPS | 30 days |
| Summary retention, VPS | Rolling 365 days including the newest 30 days |
| Incident history | 365 days; keep active incidents regardless of age |
| Live media | 32 MiB and approximately 12 seconds; never included in DB backups |

Budgets include realistic index/journal headroom and are acceptance limits, not
predictions of actual size. Manage pruning in bounded chunks; SQLite file size
may not shrink after deletion, so use free pages and scheduled incremental
maintenance rather than repeatedly rewriting the entire database.

If limits are reached, retain the newest measurements, shed oldest unsynchronized
records only as a last resort, and increment a persistent loss counter with the
discarded sequence/time range. Publish this in fresh health and show a gap.
If disk writes are impossible, keep only a bounded current health snapshot in
memory, report storage failure when networking permits, and never claim durable
collection. UPS presence does not remove this failure mode.

## Retry and replay

- Live request timeout: ten seconds. Exponential backoff with jitter starts at
  two seconds and caps at five minutes. Keep one in-flight telemetry request.
- On reconnection, prioritize a new live health batch before historical replay.
  Older timed-out live batches can be resent for storage without affecting health.
- Limit replay to four batches/minute, up to 500 records each, in addition to two
  scheduled live batches/minute. Device telemetry quota is twelve requests/minute.
- HTTP 429 honors `Retry-After`; 5xx/timeouts retry. Authentication errors stop
  replay and surface a local configuration failure. Do not hammer bad credentials.
- Other 4xx failures quarantine the immutable batch and preserve its members for
  diagnosis/rebatching; a bad record must not stall all future live health reports.
  Never silently drop a rejected measurement. Bound quarantine to the queue budget.

## Aggregation and energy

Produce UTC-minute summaries with count, expected count, min, max, average, and
coverage per metric. Compute averages from sums/counts when rolling minutes into
longer chart intervals; do not average averages without weighting. Empty or
unknown buckets contain null values and zero coverage. Preserve min/max so a
short excursion is not hidden by averaging.

Use consumed-energy counter differences between valid consecutive power readings,
not sampled watts alone. A counter drop, device replacement, or discontinuity
starts a new epoch and produces an unknown delta until a valid pair exists. Do
not subtract values from different epochs or generate negative consumption.
For a gap spanning minutes, retain any valid total over the gap as an interval
total, but do not invent a per-minute distribution. Mark individual minute energy
unknown until actual Shelly historical records can supply it; historical recovery
is a later optional enhancement, not assumed in V1.

## Public reads

For VPS current values, mark water, ambient, and power values stale after sixty
seconds without a valid observation. This accommodates thirty-second report
batching; do not reuse the Pi's fifteen-second local Shelly timeout as the VPS
display threshold. On the Pi, water/ambient become stale after twenty seconds
and power after fifteen seconds. The locally sampled minute energy counter uses
120 seconds; unscheduled counter reads do not invalidate its last real attempt.
Fresh reports carrying invalid samples or an
unhealthy acquisition age must not falsely restore an old reading to `ok`.

Publish only allowlisted numeric metrics, observation time/age, quality, coverage,
and coarse incident status. No device IDs, serials, IPs, secrets, logs, or exception
messages. History uses exclusive `to` and inclusive `from`, UTC buckets, and at
most 2,000 points. Supported maximum spans are raw: two hours; 1m: one day; 15m:
fourteen days; 1h: eighty-three days; 1d: 365 days. `auto` chooses the finest
available resolution fitting the span and point limit. Raw data older than thirty
days is not available. Reject unsupported explicit ranges with HTTP 422.
