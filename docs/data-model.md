# Local Data Model and Retention

Updated: 2026-12-20. SQLite is authoritative on the dedicated Pi; AWS is deferred.

## Observations and freshness

Samples have immutable IDs, boot/sequence identity, monotonic uptime, kind, raw
metric values/quality and an optional trusted UTC observation timestamp. Water
includes raw/effective temperature and uncalibrated-v1 with zero correction.
Unknown UTC is null and excluded from time-based histories and summaries.

Latest attempts and latest-valid values are indexed separately. Water/ambient
values become stale after twenty seconds, power/current/voltage after fifteen
seconds and energy after 120 seconds. A failed latest attempt immediately makes
an old valid value stale. Unscheduled energy reads are not failed attempts. Values
from another process boot remain stale until new observations arrive.

## SQLite tables and migration

Checksummed schema v1 is preserved. Additive schema v2 introduces the local history
and alert/media support without rewriting or deleting v1 observations:

| Table | Responsibility |
| --- | --- |
| samples / metrics | Immutable observations, attempted/valid values and indexed time/latest reads |
| summaries | Per-metric UTC minute sum/min/max/count and expected count |
| energy_intervals | Valid whole counter intervals, retained separately without invented minute distribution |
| alert_state | Durable evaluator cursor, per-rule continuity and active incident identity |
| incidents | Sanitized firing/resolved history plus private delivery-acceptance bookkeeping |
| notifications | Durable pending/accepted opening, reminder and recovery intents |
| metadata / loss_ranges | Device binding, queue counters, loss accounting and private maintenance expiry |
| outbound / batches | Legacy immutable remote synchronization, dormant in local-only mode |
| camera_usage | Persistent UTC monthly byte reservation in the separate camera database |

Migration validates every known checksum and rejects unknown versions. It
backfills known-UTC v1 summaries/energy intervals atomically. A sufficiently large
old store can exceed startup migration deadlines; retain a verified snapshot and
test the upgrade before production. The previous binary cannot open schema v2.

## Atomicity and local-only operation

Sample, per-metric values and summaries/energy evidence commit in one transaction.
With upload_enabled: false, new samples have queued=0 and create no outbound rows.
There is no remote worker and no ingestion URL/token requirement. Legacy queued
samples/batches remain intact; local-only maintenance does not age-prune or shed
them. They consume disk space and require a backed-up operator migration before
future synchronization. Do not fabricate ACKs or erase a queue to hide pressure.

Explicit remote mode retains the existing durable batch/ACK retry implementation;
its receiver remains an AWS TODO. Define its future monitoring-acceptance and
retry/deduplication horizon before activation. Replay cannot establish liveness,
regress incident state or generate past temperature notifications.

## Aggregation and energy

Retain detailed observations for thirty days and minute summaries/valid energy
intervals for a rolling 365 days. Min/max preserve excursions; rollups use total
sum divided by total valid count, not averages of averages. Coverage is valid
count divided by expected sampling opportunities, capped at one; current default
cadences are six sensor and twelve power samples per minute. Missing buckets have
null values, zero count and zero coverage.

Energy uses consecutive valid cumulative counters from the same epoch and boot,
with a positive time interval no longer than ninety seconds and no counter drop.
Do not integrate sparse watts or subtract across resets. Retain the full valid
counter interval and its delta. An interval contributes to an aggregate only when
fully contained in that output bucket and query range; a cross-minute interval
cannot be assigned arbitrarily to one minute. Energy coverage sums the included
interval duration divided by the output bucket duration. Finer buckets may be
unknown while a longer bucket can contain the valid total.

Raw energy points report valid interval deltas at the ending observation; absent
unscheduled readings produce no point. Invalid/discontinuous pairs are null.
Future Shelly historical recovery is optional and not assumed.

## Bounded public reads

Ranges are [from,to), trusted UTC only, with at most 2,000 points. Maximum spans:
raw two hours; 1m one day; 15m fourteen days; 1h 83 days; 1d 365 days. Auto chooses
the finest supported resolution fitting span/retention. Aggregate evidence uses
complete UTC minutes within the requested range. Null buckets preserve gaps.

Public current/history/incident data excludes raw internal health, private error
text, tokens, notification payloads and admin settings. Incident reads are limited
to 1..100 entries, most recently updated first. Internal health remains private.

## Budgets and recovery

Default detailed retention is thirty days, legacy queue payload budget 2 GiB,
DB/journal pressure threshold 8 GiB and free-space reserve 2 GiB. Warning begins at
6 GiB. Maintenance is bounded to 500 detailed samples per tick and incremental
vacuum; summaries and intervals expire after 365 days. These are pressure budgets,
not filesystem quotas. In local mode, retained pending remote records can prevent
space reclamation; address the legacy backlog explicitly.

The camera uses its own database and 100 GiB/month payload limit, reserving bytes
before response writes. Measurement backups include local incident/outbox state.
Restore and new boot reset pending continuity, while firing incidents need fresh
evidence to resolve. Provider acceptance can be uncertain after rollback or timeout.
See [backups](backups.md) and [alerts](alerts.md).
