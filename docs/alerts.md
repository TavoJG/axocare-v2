# Alert State Machine and Operations Matrix

Status: Pi-local evaluator and durable Pushover delivery implemented; actual
hardware and provider delivery acceptance remain pending. AWS is on standby.

The Pi owns evaluation and delivery in the current phase. Shelly is intentionally
disabled for this installation; its missing-data rule and pending deliveries are
suppressed while disabled, without fabricating recovery of old incidents. Installation-silence
checks below are a future external-monitoring TODO and are not evaluated locally.
Pushover requires a working Pi and internet connection. Pending temperature
continuity resets across boot/invalid/gapped evidence; active incidents persist.
Maintenance is a private CLI operation capped at two hours; delivery is suppressed
while evaluation continues. A fully unwritable database can delay a new durable
incident/notification until writes recover. No independent outage channel exists.

## Rule matrix

| Rule | Trigger and persistence | Recovery | Delivery |
| --- | --- | --- | --- |
| High water temperature | Effective DS18B20 > 20.5 C continuously for 60 s | <= 20.0 C continuously for 60 s | Pushover priority 1; 20-minute reminders |
| Low water temperature | Effective DS18B20 < 14.0 C continuously for 300 s | >= 14.5 C continuously for 60 s | Priority 0; 20-minute reminders |
| Installation silent (AWS TODO) | No eligible live report for 180 s; evaluate every 60 s | One fresh authenticated eligible live report | Priority 0; 20-minute reminders |
| Water unavailable | No valid water observation for 60 s while reports remain current | One fresh valid water sample | Priority 0; 20-minute reminders |
| Shelly unavailable | No valid power observation for 60 s while reports remain current | One fresh valid power sample | Priority 0; 20-minute reminders |
| Ambient unavailable | No valid ambient module observation for 300 s while reports remain current | One fresh valid ambient observation | Priority 0; 20-minute reminders |
| Storage failure | Fresh health reports a failed durable write; immediate | Fresh health confirms a successful durable write | Priority 0; 20-minute reminders |
| Disk/backlog/loss | Fresh health exceeds data-model warning budget or reports newly increased loss count | Budget back below threshold for 60 s; a loss event is recorded, not undone | Priority 0; coalesce new loss reports within 20 minutes |
| Clock unavailable | Unsynchronized clock reported for 60 s | Synchronized fresh report | Priority 0; 20-minute reminders |

Ambient availability means valid room temperature, humidity, and pressure at the
configured module; retain partial metric values and name missing channels in a
single ambient incident. It must not create multiple notifications for one bus
failure. Acquisition or I2C initialization errors count toward missing-data time.

Cooling activity inference, ineffective-cooling diagnosis, and cycling-duration
alerts are disabled until commissioning establishes the power baseline and
thermostat/DS18B20 relationship. Show measured power and `unknown` activity in the
meantime. Camera errors appear as camera-unavailable status during demand and do
not trigger Pushover in V1. No ambient temperature/humidity threshold alerts are
defined beyond missing data.

## Continuity and freshness

At exactly 20.5 C or 14.0 C, do not start the corresponding temperature incident.
Once firing, the incident stays open throughout hysteresis until its recovery
boundary and recovery duration are satisfied. Use effective temperature with the
recorded calibration version; the current offset is zero.

Evaluate new eligible live observations in per-boot sequence order. Temperature
timers require consecutive valid observations with at most twenty seconds between
scheduled ten-second readings. Any larger gap, invalid water reading, boot change,
clock uncertainty, or explicit data-loss range resets pending trigger/recovery
timers. A firing incident remains open through uncertainty; missing data is not
evidence of recovery. Seven valid ten-second readings spanning sixty seconds
can establish the high trigger or recovery; the low trigger requires 300 seconds.

Use Pi process monotonic time for within-process silence and retry timers; persist UTC
deadlines and observation evidence to restore after restart. Re-evaluate persisted
deadlines on boot, but do not infer observation continuity across unproven gaps.
Older/reordered data cannot move a watermark backwards. A late record received
after the continuity limit can be stored as history but cannot retroactively prove
an active trigger or recovery. Never notify for a completed backfilled excursion.

Start a missing-component timer from the last good observation, or from the first
fresh report of the current enrollment if no good sample exists. Arm an
installation's silence check explicitly at commissioning; do not send outages for
an unprovisioned or intentionally disabled installation. Initial grace is 180 s.
Clock-invalid authenticated reports indicate transport activity but cannot clear
the eligible-live silence condition; include clock uncertainty in the description.

## Persistence, correlation, and delivery

Persist `pending`, `firing`, and `resolved` incident state with evidence watermarks.
One active incident per installation/rule. Update state and create notification
intent in the same SQLite transaction. The delivery worker has its own bounded
queue and timeouts; ingestion and rule evaluation do not wait on Pushover.

Send one opening and one recovery notification per notified incident. Schedule a
reminder twenty minutes after the most recent provider-accepted opening/reminder.
If a request times out, retain uncertain-delivery state; retry with backoff and
accept that a duplicate is possible. Delivery is not exactly-once. Retry starts at
30 s and caps at five minutes; respect provider throttling. Mark successful only
when both HTTP and the provider's application response indicate acceptance.

Before sending, recheck current incident state. Replace an undelivered opening
that already resolved with a single explicitly historical episode summary; never
describe it as presently firing. Do not emit a separate misleading recovery for
an opening that was never accepted. Coalesce redundant reminder intents. Pushover
emergency priority 2 and acknowledgement polling are not part of this version.

During installation silence, send the installation incident and suppress new
dependent water, ambient, and Shelly notifications. Preserve their state and
resume evaluation after fresh reports. Continue reminders for an already-notified
temperature incident with explicit stale-data wording; do not imply its old
temperature is a new measurement. Report current temperature age and last valid
value in all relevant notifications.

## Maintenance and restart

Provide private, host-local operational control for a maintenance expiry and
reason; no public administrative endpoint. Default maximum window is two hours,
with explicit renewal. Record/evaluate incidents while suppressing their delivery.
At expiry, notify once for still-active incidents; do not replay every suppressed
transition. If an earlier notified incident resolved during maintenance, send its
recovery after maintenance rather than leaving the user with a permanently open
notification. Maintenance does not disable local collection or health reporting.

Restore state and overdue timers on restart. After restoring an old database,
wait for a fresh Pi health report before reconciling measurement incidents, while
continuing eligible installation-silence evaluation. Never replay old notification
outbox entries blindly after backup rollback.

## Explicit limits

UPS presence does not identify the cause of silence. Without independent power
and network telemetry, say the installation is unreachable, not that power failed.
The owner deferred external VPS monitoring: if the VPS, its evaluator, or its
Pushover delivery path fails, there is no independent V1 notification. A local
health endpoint does not replace that missing watchdog.
