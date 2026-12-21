# External Monitoring Design

Status: AWS monitoring deferred by the owner. The selected adaptation uses a
dedicated Pi 4 Model B, the V1 USB webcam, and a Pi-hosted dashboard exposed through
DDNS and direct HTTPS. The earlier DigitalOcean design below is retained as
reference and does not authorize a VPS or AWS deployment.

Updated: 2026-12-20.

## Current phase: Local Pushover alerts

The owner selected the Pi as the current alert evaluator and Pushover sender.
Preserve the existing temperature and sensor-freshness rules, priorities,
20-minute reminders, and recovery notifications from the [alert matrix](alerts.md).
Keep acquisition independent of notification requests.

Persist incident state and notification intents in local SQLite, and deliver
notifications through a bounded worker with provider-response validation,
backoff, and explicit uncertain-delivery handling. Restarts, stale data, and
historical readings must not create false recoveries or replay old incidents.
Store Pushover credentials privately on the Pi, never in dashboard assets or
public responses. Delivery requires a working Pi and internet connection.

Add an explicit local-only runtime mode before deployment: remote upload is
disabled, no remote receiver URL/token is required, and new local samples do not
create a permanent remote-upload backlog. Preserve any existing pending records
without fabricating acknowledgements; define their migration/reactivation before
enabling a future receiver. Local history and the notification outbox remain
durable independently of remote synchronization. This mode is implemented in the current software; physical deployment and
acceptance remain pending.

## TODO: Resume AWS external monitoring

The owner explicitly placed AWS monitoring on standby. Keep the future design
documented, but do not provision AWS resources or implement the AWS receiver,
evaluator, or notification delivery as part of the current adaptation.

- [ ] Resume API Gateway HTTP API, Lambda, DynamoDB, and EventBridge Scheduler
  planning when the owner requests external monitoring again.
- [ ] Define durable monitoring acceptance, retry/deduplication retention, and
  separation of live health from replay before changing the telemetry contract.
- [ ] Preserve the existing temperature, sensor-freshness, reminder, and recovery
  requirements when migrating alert ownership from the Pi. Define a coordinated
  cutover so local and AWS evaluators do not send duplicate notifications.
- [ ] Implement independent disconnection detection and Pushover delivery after
  the external monitor is resumed and accepted.

Until an external monitor is implemented and enabled, a Pi failure or home internet
outage has no independent disconnection notification. The public dashboard and
history may be unavailable during that outage, as accepted by the owner. The
implemented uploader still requires a receiver and durable acknowledgements;
the local-only runtime mode above must be selected and verified before deployment. Do not
point it at an absent receiver or silently accumulate a permanent backlog.

## Earlier DigitalOcean design (reference)

The sections below describe the previous remote-history architecture. Statements
about selected hosting, port forwarding, remote alert ownership, and outage
availability are superseded by the adaptation and standby decision above.

### Earlier confirmed scope

- Monitor one aquarium independently of the Raspberry Pi's availability.
- Provide a dashboard with history accessible outside the home.
- Deliver notifications through Pushover.
- Retain 30 days of detailed readings and one year of minute summaries.
- Apply the approved temperature limits, persistence, and recovery boundaries in
  [the main design](design.md#water-temperature-alert-thresholds).
- Keep calibration deferred, with no temperature correction applied initially.
- The historical VPS candidate uses nginx and Let's Encrypt; deployment
  hostnames are private configuration, with `axocare.example.com` as a placeholder.
- Cloudflare is DNS-only. The owner deferred independent VPS health monitoring
  for V1; a VPS/evaluator failure has no independent notification.
- The development server will back up the VPS database weekly using cron. DigitalOcean
  automatic backups are excluded. Retain four successful copies; see the
  [backup design](backups.md).
- Camera viewing is in scope; AI and previous-history import are excluded.
- Existing LAN services and private network topology are outside this public
  design record.
- The remote dashboard and its read-only data are publicly accessible without
  sign-in, with request throttling. Administration and telemetry ingestion are
  separate authenticated operations.
- The estimate assumes an existing Cloudflare-managed domain. All example
  hostnames must be replaced during private provisioning.

## Common architecture

The Pi collects and persists readings locally, then initiates authenticated
outbound connections to the external service. Do not expose the Pi through router
port forwarding. The remote dashboard queries the remote data store, so it remains
available during home connectivity failures and displays the last-known values
with their age and an explicit stale indication.

```mermaid
flowchart LR
    Sensors[Water and ambient sensors] --> Pi[Go service and local SQLite]
    Shelly[Shelly local readings] --> Pi
    Pi -->|Authenticated outbound telemetry| Ingestion[Remote ingestion]
    Ingestion --> Store[Remote history and incident state]
    Store --> Evaluator[Alert evaluation]
    Timer[Periodic silence check] --> Evaluator
    Evaluator --> Delivery[Durable notification queue]
    Delivery --> Pushover[Pushover]
    Store --> API[Public read-only API with throttling]
    API --> Dashboard[Remote dashboard]
```

The remote evaluator owns notification decisions. The Pi does not independently
send the same Pushover alerts. A future local fallback would require explicit
coordination and is outside this proposal.

## Reporting and freshness

Sampling and reporting intervals and the water-temperature thresholds, persistence,
and recovery boundaries are approved. The owner also approved the outage timing
below and sixty seconds of consecutive valid readings to resolve temperature
incidents after crossing their recovery boundary.

| Item | Behavior and decision status |
| --- | --- |
| Water and ambient sampling | Approved: every 10 seconds |
| Shelly instantaneous sampling | Approved: every 5 seconds using local HTTP |
| Outbound report | Approved: every 30 seconds, batching intermediate samples and health |
| Missing installation reports | Incident after 3 minutes without a fresh live report |
| Remote silence check | Every minute; installation outage detection approximately 3 to 4 minutes after the last valid live report, excluding delivery delay |
| Missing valid water readings | Incident after 60 seconds while installation reports are current |
| Missing Shelly readings | Incident after 60 seconds while installation reports are current; local inferred activity becomes unknown earlier, as specified in the main design |
| Missing ambient readings | Warning after 5 minutes while installation reports are current |

Include stable device identity, boot identity, sequence number, sample IDs,
observation timestamps, validity, per-sensor last success, clock synchronization
status, database-write status, and outbound backlog information. The exact schema
and versioning rules must be specified before implementation.

Persist every water sample needed for the approved consecutive-observation timer;
do not transmit only a 30-second average or latest reading. Process observations
in order and idempotently. Separate live reporting from historical replay, and
prioritize live reports after reconnection. Replayed history cannot restore
liveness or generate notifications for already-ended temperature excursions.
Missing sequence ranges reset pending continuous-temperature timers. The
[data model](data-model.md) and [alert matrix](alerts.md) define freshness,
continuity and clock-skew handling; uncertain observations cannot prove health.

On a healthy connection, the high-temperature rule fires after 60 seconds of valid
observed exceedance, plus up to a sampling interval and a report interval for a
new crossing. This is roughly 60 to 100 seconds before processing and Pushover
delivery delays, rather than a guaranteed one-minute notification.

## Incidents and notifications

Persist each incident and its delivery intent atomically. Track notification
attempts, retry with bounded backoff, and record provider acceptance separately
from user acknowledgement. Provider timeouts can produce uncertain delivery;
do not claim exactly-once delivery to Pushover. Recheck incident state before
sending queued notifications so a delayed alert cannot describe an already-ended
condition as current.

Approved notification behavior:

- High-temperature incidents use high-priority Pushover delivery with reminders
  every 20 minutes. Emergency repetition requiring acknowledgement is not selected.
- Low temperature and component outages use normal priority.
- Send one opening notification and one recovery notification per incident.

Specified additional operating behavior:

- Remind about other unresolved incidents every 20 minutes as well.
- While installation communication is lost, issue one installation incident and
  suppress new dependent sensor/chiller notifications. Keep existing incidents
  open; do not resolve them from missing data.
- Clear communication loss on a valid fresh report. Resolve sensor outages on
  fresh valid measurements. Temperature recovery requires sixty seconds of fresh
  consecutive readings on the recovery side of its approved boundary.

After remote restart, restore incident state and overdue checks. Never rely on
in-memory timers alone. Define maintenance suppression and first-enrollment grace
before connecting the real installation.

## Selected DigitalOcean architecture

Deploy a small Linux VPS containing:

| Component | Responsibility |
| --- | --- |
| Go monitoring application | Authenticated telemetry ingestion, validation, history queries, alert evaluation, silence checks, reminder and delivery retries |
| VPS SQLite database | Remote copy of history, minute summaries, device health, incidents, and pending notifications; separate from the Pi's local database |
| Built dashboard assets | Publicly reachable frontend served from the VPS and querying the VPS API |
| TLS reverse proxy | Selected nginx with Let's Encrypt for public HTTPS, same-origin routing, and request limits |
| Tailscale client | Private server administration and optional narrow diagnostic access to home devices through the Pi 4 |
| systemd, bounded logs, and backup jobs | Restart, operation, retention, backup, and recovery |

The Go application can serve the static dashboard assets as well as its API;
the proxy handles HTTPS. No frontend build toolchain, MQTT broker, Redis, or
separate SQL server is required for this candidate. Pushover remains an external
service called by the Go application, not software hosted on the VPS.

Use a dedicated Pi ingestion credential. Public dashboard reads do not require
user sessions. Keep Pushover credentials on the VPS and administration on Tailscale.
Apply request-size, query-range, and rate limits. Any future configuration or
incident acknowledgement operations remain authenticated. See the
[public access design](public-access.md) for Cloudflare, TLS, and throttling.
Define APIs in OpenAPI YAML before implementation.

### Tailscale and home-network roles

The confirmed Pi 4 subnet router allows authorized tailnet nodes to reach LAN
devices without installing Tailscale on each of them, subject to route acceptance,
access rules, and firewall configuration. DNS and subnet routing are distinct
roles. Verify addressing, approved routes, and grants before deployment.

Recommended normal data flow remains outbound HTTPS from the Pi Zero to the VPS,
with durable local buffering. This does not require Tailscale on the constrained
Pi Zero or a route from the LAN to the VPS's Tailscale IP. Advertising the home
subnet alone must not be assumed to provide that outbound route.

Use the VPS's Tailscale connection for private administration and optional
diagnostics, not as the sole normal collection path. Limit its LAN access to the
specific devices and ports needed; joining the tailnet does not require granting
the VPS broad access to the home network. Do not expose the Shelly or Pi API
through public router forwarding.

An alternative is for the VPS to pull incremental data from the Pi over Tailscale.
That would require an explicit cursor/acknowledgement and gap-recovery contract,
not just periodic requests for the latest value. It also adds the Pi 4 routing
path to collection dependencies. Keep this as an alternative rather than combining
push and pull as competing primary ingestion paths.

The VPS must resolve public names and reach Pushover without depending on the
home Pi 4 DNS service. Use appropriate split DNS if internal names are required;
do not automatically adopt an unavailable home resolver for all VPS lookups.
Separately examine the Pi Zero's DNS dependency on the Pi 4: a local DNS failure
can interrupt outbound reports even if the Pi Zero and internet link are healthy.

If the Pi 4 fails, private diagnostic access to the home subnet can be lost. If
home internet fails, data synchronization stops. In both cases, the VPS dashboard
can still display its stored history and evaluate missing-report incidents as
long as the VPS and its public dependencies remain healthy. Do not label a lost
subnet route as proof of home power loss.

Start evaluation with a 1 GiB Basic Droplet at USD 6/month base price. The 512 MiB
option is USD 4/month, but 1 GiB provides more room for the OS, TLS proxy, service,
and history queries. Suitability still requires measurement. Backups, domain,
taxes, independent watchdog, and any overages are additional costs.

Advantages are a short deployment path, familiar Go/SQLite, simple relational
history queries, and predictable base pricing. Responsibilities include OS and
dependency updates, certificate renewal supervision, disk monitoring, tested
backups, and recovery of the entire VPS. A VPS outage affects both dashboard and
notifications until recovered.

## AWS alternative considered

The following components document the comparison only. AWS was not selected:

- IoT Core with a per-Pi X.509 certificate and narrowly scoped publish and
  acknowledgement subscriptions.
- IoT rules and Lambda for ingestion, validation, persistence, and alert evaluation.
- DynamoDB for bounded historical partitions, current health, incident state,
  idempotency, and pending delivery records. History queries must be designed
  around device and time ranges, avoiding full-table scans.
- EventBridge Scheduler invokes a minute-based evaluator for silence, reminders,
  and pending notification retries. Do not use DynamoDB TTL expiration as a timer.
- A delivery Lambda calls Pushover using a server-side secret. Avoid a VPC/NAT
  Gateway unless another requirement makes one necessary.
- API Gateway HTTP API and Lambda for public read-only dashboard queries, with
  appropriate throttling and bounded queries. Cognito is not required for the
  selected anonymous read-only dashboard.
- S3 and CloudFront for static dashboard hosting. Filter public data at the API;
  the browser must not receive the device certificate or Pushover secrets.

Ingestion returns an application acknowledgement only after durable acceptance.
Design conditional state updates to prevent concurrent Lambda invocations or
out-of-order telemetry from regressing last-seen state or creating duplicate
incidents. Select retry destinations, poison-message handling, and alarms before
implementation.

This avoids VPS administration, but introduces more infrastructure, permissions,
deployment dependencies, and service-specific failure handling. AWS management
does not remove the need to monitor application evaluation and delivery failures.

## Cost comparison basis

See the [monthly cost estimate](cost-estimate.md) for the approved retention,
workload assumptions, AWS breakdown, and selected external backup approach.

A 30-day month with one report every 30 seconds produces 86,400 live reports and
43,200 minute-based scheduled evaluations. Add acknowledgements, retries, replay,
and dashboard reads separately. Measure actual batch size; AWS IoT message billing
uses size increments, so do not assume each report is always one billing unit.

The preliminary estimate uses US East (N. Virginia), compact records, light
dashboard usage, bounded logs, and database recovery protection. Validate it after
selecting the region and measuring payload and item sizes. Do not base the decision
on temporary credits or assume free-tier eligibility. Set billing alerts once a
budget is agreed.

Pushover individual use is currently a USD 4.99 one-time purchase per receiving
platform, without an individual subscription; any already purchased license can
be reused subject to the account's terms and message limits.

The owner selected DigitalOcean for the implementation target. The AWS estimate
is retained for reference, not as a second deployment to implement.

## Implementation contracts and verification

- [OpenAPI](../api/openapi.yaml) defines public reads, ingestion and camera control.
- [Data model](data-model.md) defines sample/summary fields, retention and replay.
- [Alert matrix](alerts.md) defines cadence, grace, recovery and delivery rules.
- [Operations](operations.md) defines the 1 GiB VPS default, region/OS, weekly
  backup execution default, credential/TLS provisioning and restoration.
- Independent VPS watchdog is explicitly deferred. A healthy VPS detects home
  failures, but VPS/evaluator failure and Pushover outage have no independent
  delivery channel in V1. See the [deferred watchdog note](watchdog.md).
- Tests for temperature boundaries and continuity, absent reports, stale sensors,
  duplicate and reordered batches, replay, unsynchronized clocks, process restart,
  concurrent evaluation, database failures, and uncertain notification delivery.

## Sources

Pricing and service references reviewed on 2026-12-18:

- [DigitalOcean Droplet pricing](https://www.digitalocean.com/pricing/droplets).
- [AWS IoT Core pricing](https://aws.amazon.com/iot-core/pricing/).
- [AWS Lambda pricing](https://aws.amazon.com/lambda/pricing/).
- [DynamoDB pricing](https://aws.amazon.com/dynamodb/pricing/).
- [EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/).
- [API Gateway pricing](https://aws.amazon.com/api-gateway/pricing/).
- [Cognito pricing](https://aws.amazon.com/cognito/pricing/).
- [Pushover pricing](https://pushover.net/pricing).
- [Pushover API](https://pushover.net/api).
- [Tailscale subnet routers](https://tailscale.com/docs/features/subnet-routers).
- [Tailscale Serve and tailnet-only hosting](https://tailscale.com/docs/features/tailscale-serve).
