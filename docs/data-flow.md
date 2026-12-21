# Local Data Flow and Deferred Remote Monitoring

Updated: 2026-12-20.

The dedicated Pi owns acquisition, SQLite history, aggregate queries, incident
state, notification intents and public API reads. Browser requests reach nginx over
DDNS/direct HTTPS and are forwarded only to allowlisted internal routes. The
embedded dashboard never communicates with SQLite, sensors, Shelly, Pushover or a
future AWS credential directly.

1. Independent acquisition workers collect water/ambient and Shelly observations.
2. SQLite commits samples, metrics and minute summaries together. With remote
   upload disabled, new sample rows are not placed in outbound.
3. The local evaluator reads fresh current-boot observations in sequence order.
   It transactionally updates continuity state, incidents and delivery intents.
4. A separate worker validates Pushover HTTP/application acceptance, persists
   delivery results and retries uncertain failures. Acquisition never waits on it.
5. Read APIs expose only allowlisted metrics, explicit freshness and sanitized
   firing/resolved incident history. Camera demand and HLS run in a separate service.

## Local-only operation

Set upload_enabled to false explicitly. No remote URL/token is read and no uploader
worker runs. New history persists without remote queue growth. Existing pending
samples/batches are preserved, not acknowledged or silently removed by local-only
maintenance. A backlog inherited from a legacy store can consume space and must be
reviewed before future remote-mode activation; export/backup it first.

Current alert state and pending notifications are included in Pi database backups.
After restore, reset pending continuity using the new boot and reconcile active
incidents with fresh evidence. A rollback can make provider delivery uncertain;
exactly-once delivery is not promised.

## AWS TODO

AWS is on standby. Do not implement or provision its receiver/evaluator in this
phase. Future reporting would preserve intermediate observations every thirty
seconds, durable monitoring ACKs, retry/deduplication retention and live/replay
separation. Replayed history cannot clear installation silence or send past
excursions as active alerts. Transfer notification ownership explicitly before
activating AWS to avoid duplicate senders.

An unavailable Pi or home internet connection currently means unavailable public
reads and no independent outage notification. See [the AWS TODO](external-monitoring.md#todo-resume-aws-external-monitoring).
