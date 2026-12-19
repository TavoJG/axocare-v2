# Axocare V2 Design

Status: V1 design specified; the local Pi monitoring service and deployment
templates are implemented. Hardware acceptance remains required. The VPS,
dashboard, alerts, and camera agent remain planned; no deployment has occurred.

Updated: 2026-12-18.

## Purpose and confirmed requirements

Replace `../axocare-control` with a monitoring-focused system:

- Use a Raspberry Pi Zero W 1.1 to acquire and persist temperature and humidity.
- Monitor one aquarium, retaining the DS18B20 water sensor and the AHT20/BMP280
  ambient module from the previous system.
- The aquarium houses an axolotl. The owner selected water-temperature alert
  thresholds below 14.0 degrees Celsius and above 20.5 degrees Celsius, with
  higher operational priority for the high-temperature incident.
- Place the DS18B20 in the aquarium water and use it as the water-temperature
  input for monitoring.
- Run one local Go service for acquisition, SQLite storage, and a read-only API.
- Use the owner's 128 GB microSD with Raspberry Pi OS Lite 32-bit. Verify the
  exact image against the original Pi Zero W and OV5647 before deployment.
- The owner confirmed UPS support for the installation. Verify covered devices
  and runtime during commissioning; do not assume the chiller is UPS-backed.
- Poll the Shelly over local HTTP every 5 seconds, sample water and ambient
  sensors every 10 seconds, and send telemetry to the VPS every 30 seconds.
- Use authenticated HTTPS with JSON batches for Pi-to-VPS reporting. gRPC was
  considered and not selected.
- Monitor an external chiller using a Shelly EM Mini Gen4.
- The chiller is a Peltier unit, as confirmed by the owner. The Shelly will
  measure only the chiller's supply, excluding any separately powered pump.
- The chiller connects directly to AC and has its own thermostat, configured to
  start cooling at 19.0 degrees Celsius and stop at 18.5 degrees Celsius.
- Observe chiller operating state and electrical consumption.
- Use DigitalOcean for external monitoring and a public read-only dashboard,
  nginx with Let's Encrypt at `axocare.example.com`, and Pushover for notifications.
- Include camera viewing using the owner's OV5647 5 MP module sold for the Pi
  Zero family. Public on-demand H.264/HLS video and its limits are specified;
  connector and hardware performance require acceptance checks; see the
  [camera design](camera.md).
- Exclude AI features and start with new history; do not import previous data.
- Use Pushover high priority for high-temperature incidents with reminders every
  20 minutes. Other incidents use normal priority; send recovery notifications.
- Retain 30 days of detailed readings and one year of minute summaries.
- Back up the VPS database weekly using cron on the owner's development server;
  retain four successful copies and do not use DigitalOcean automatic backups.
  Execution time remains open.
- The home LAN is accessible through a Pi 4 Tailscale subnet router that also
  provides DNS. The dashboard is publicly readable without sign-in, with
  throttling. Ingestion and administration remain authenticated. The owner has
  `example.com` registered with Cloudflare.
- Use Cloudflare DNS-only and connect public HTTPS directly to nginx. Independent
  VPS monitoring is deferred by the owner; VPS failure has no external alert.
- Complete design and documentation before implementation.
- Do not actuate relays, switch the chiller, or implement temperature control.

## Existing system context

The previous project uses a DS18B20 water sensor, an optional AHT20/BMP280
ambient module, SQLite, a Python controller and API, a Vue/TypeScript dashboard,
and separate Go camera and health-check services. Its health checker already
includes outage deduplication, reminders, and recovery notifications.

Sensor reuse, one aquarium, remote dashboard history, and camera viewing are
confirmed. Previous-history import and AI are excluded. Detailed dashboard and
camera behavior remain to be specified.

## Selected local architecture

Run one Go application under systemd, with independent internal components for
sensor acquisition, Shelly ingestion, SQLite persistence, a durable outbound
queue, a read-only HTTP API, synchronization, and health reporting.

Acquisition must not wait for API requests or remote network operations. A failed
ambient sensor must not prevent water temperature storage. API availability and
sensor freshness must be reported separately. Bound query ranges and result sizes
so history requests cannot exhaust the Pi.

The owner selected a combined service for measurement, storage, local API, and
synchronization. Camera capture is a separate design concern and is not implicitly
part of this process. A process crash affects all in-process components;
systemd restart and external heartbeat monitoring mitigate this risk. Verify
resource suitability on the actual Pi before acceptance.

The local API reads the Pi database for LAN diagnostics; the public dashboard API
runs on the VPS and reads its own remote database. Outbound authenticated HTTPS
uploads synchronize data without exposing the Pi to the internet. See the
[API placement and data flow](data-flow.md) for responsibilities and recovery.

The original Zero W has a single-core ARM11 CPU and 512 MB RAM. Target 32-bit
Linux ARMv6 builds (`GOARCH=arm`, `GOARM=6`), rather than reusing the old Pi 4
build scripts. Target `mattn/go-sqlite3` with CGO and verify its ARMv6 toolchain on
the actual Pi as phase 1; see [operations](operations.md). Do not assume a pure-Go
driver supports this target. Build application and frontend assets off-device.

## Shelly integration options

The EM Mini Gen4 supports MQTT and local HTTP integration. MQTT requires a broker;
enabling MQTT does not make the Shelly a broker.

| Path | Benefits | Tradeoffs |
| --- | --- | --- |
| Shelly to local MQTT broker to Go | Local collection during internet outages; asynchronous updates | Additional broker to install, secure, and supervise |
| Go polls Shelly local HTTP RPC | Fewer local services; explicit sampling schedule | Polling latency; transitions between polls can be missed |

### Selected integration: local HTTP polling

The owner selected HTTP RPC polling from Go. This avoids
adding a broker solely for one device and keeps local collection independent of
internet access. MQTT is not required for the selected architecture.

The model's official documentation lists `em1:0` for instantaneous measurements
and `em1data:0` for energy data, with onboard records at one-minute intervals.
Use the read methods of these components; verify responses on the actual firmware.

Proposed initial operating parameters, subject to validation:

- Poll instantaneous values every five seconds with no overlapping requests.
- Set a two-second request deadline and reuse HTTP connections.
- Use a DHCP reservation and a configured local address for the Shelly.
- Read cumulative energy periodically, initially every minute, and use counter
  differences for consumption rather than integrating five-second power samples.
- Track last successful observation separately from the most recent failed attempt.
  After fifteen seconds without valid power data, mark operating state unknown.
- Preserve errors and gaps; a request timeout must not interrupt other sensors.
- Consider historical retrieval for missed energy intervals as a separate recovery
  step; available history and counter persistence must be validated on the device.

Five-second polling gives approximate transition times, subject to device refresh,
network delay, and debounce. It does not capture startup current peaks or guarantee
detection of cycles shorter than the sampling interval. A cumulative energy
counter can preserve consumption across a polling gap when it remains continuous,
but cannot reconstruct precise chiller activity transitions within that gap.

Reconsider local MQTT if additional devices or independent consumers are added,
an existing broker becomes available, or event latency becomes a requirement.
MQTT also requires validation of notification triggers and cadence; it does not
automatically guarantee every transition is reported or recover missed history.
Remote transport is outbound HTTPS to the selected DigitalOcean VPS.

A remote-only broker makes local Shelly ingestion depend on internet access.
Prefer a local acquisition path if offline history is required. Forward normalized
telemetry using the application's durable queue. MQTT retained messages are
last-known values, not a historical archive.

Record available current (A), voltage (V), active power (W), and cumulative energy
with explicit units. Amperes describe current; energy consumption uses Wh or kWh.
Prefer reported energy counters over integration of sparse power samples. Confirm
exact model, firmware, components, cadence, and payloads on the purchased unit
before finalizing its contract.

### Peltier chiller and measurement boundary

Owner-provided product reference: [Amazon ASIN B0D3HQH7TB](https://www.amazon.com.mx/dp/B0D3HQH7TB?th=1).
The listing could not be retrieved during research. The owner subsequently
provided a listing screenshot showing ANGGREK branding and a marketed "1/4 HP"
rating. The owner opened the unit and identified Peltier cooling. Treat the
marketing rating as unverified; do not use it to derive electrical input power or
thermal capacity. Exact model and nameplate electrical ratings remain pending.

The owner confirms a direct AC connection and a built-in thermostat configured
to start cooling at 19.0 degrees Celsius and stop at 18.5 degrees Celsius.
Axocare observes this behavior and does not operate or change the thermostat.

The proposed measurement point is the chiller's AC input. Verify installation
against the actual hardware and installation guide. This represents total input
consumption, including internal supply losses and any fans or electronics powered
from that feed. A separately powered circulation pump is
outside the measurement boundary and cannot be monitored from this reading.

Preserve measured power and energy independently of any inferred operating state.
Use provisional states `active`, `idle`, and `unknown`, with power thresholds,
hysteresis, and debounce calibrated against actual standby and cooling behavior.
If power modulation or overlapping consumption prevents reliable classification,
report activity as unknown rather than forcing a binary inference. Stale data
must never imply idle operation.

The thermostat uses its own sensor, separate from the DS18B20. Account for sensor
offset, placement, thermal lag, and any device delays when comparing electrical
activity with aquarium temperature. The 18.5-to-19.0-degree thermostat band is not
an approved alert band. Within that band, activity depends on the previous
thermostat state; do not infer expected operation from one temperature sample.
After startup or a telemetry gap, expected thermostat state can remain unknown.
Commissioning must compare thermostat readings, DS18B20 readings, and power across
several complete cycles before enabling alerts about missing cooling activity.

### Water temperature calibration

Status: Deferred by the owner. Keep the configured correction at zero until
calibration is explicitly resumed and validated.

The DS18B20 measures aquarium water; the thermostat sensor's location is still
unknown. Compare their readings during commissioning, but do not automatically
correct the DS18B20 to match the thermostat. A difference can reflect different
measurement locations or thermal lag rather than sensor bias.

Validate a constant DS18B20 correction against an independent reference thermometer
placed beside it in stable, mixed aquarium water. Define corrected temperature as
raw temperature plus a configured offset in degrees Celsius; default the offset
to zero until validated. Record the reference, observations, and calibration date.

Store the raw and corrected readings and identify the calibration version used.
Evaluate water-temperature alerts against the corrected value while preserving
the raw value for diagnosis. Treat comparison with the chiller display as a
separate commissioning observation, not as an automatically available telemetry
channel. Preserve calibration history so later changes do not silently reinterpret
previous incidents or measurements.

Electrical activity alone does not prove water circulation or effective cooling.
Assess temperature trends using the DS18B20 separately. Long operation alone must
not be treated as a fault until expected behavior under ambient load is established.

## Persistence and connectivity

Use local SQLite with a controlled write path and bounded retention. The owner
approved 30 days of detailed readings and one year of minute summaries. The
[data model](data-model.md) specifies local/remote retention, disk and queue
budgets, clock handling, acknowledgement, and overflow behavior. The
[backup design](backups.md) and [operations runbook](operations.md) specify recovery.

Store observation and receipt times separately, use UTC for interchange, and
expose quality and freshness explicitly. Preserve partial failures without
presenting the last good reading as fresh. Define startup behavior before clock
synchronization; do not assume the Pi has a battery-backed real-time clock.

When remote history is enabled, commit samples and outbound records atomically.
Retry with bounded backoff, stable identifiers, and receiver-side deduplication.
Remove queued records after application-level acceptance; an MQTT publish
acknowledgement alone does not prove remote database persistence. Define a storage
budget and overflow policy for prolonged outages.

Backfilled samples retain their observation time and must not refresh device
liveness or generate misleading current-temperature alerts. Treat energy counter
resets and device replacement as discontinuities, not negative consumption.

## Selected external monitoring

See [External monitoring design](external-monitoring.md) for the common behavior,
remote dashboard requirements, deployment comparison, and approved timing.

| Option | Proposed responsibilities | Operational considerations |
| --- | --- | --- |
| DigitalOcean VPS | Receive authenticated outbound reports; persist last-seen and incident state; evaluate reports and silence on a timer; call Pushover | OS updates, TLS, backups, monitor availability |
| AWS | IoT Core ingestion; Lambda evaluation; DynamoDB state; scheduled silence checks; Pushover or SNS delivery | Credentials, IAM, retries, duplicate events, infrastructure definitions |

The owner selected DigitalOcean with nginx and Let's Encrypt at `axocare.example.com`.
The alternatives above record the comparison, not parallel implementation targets.
AWS IoT, Lambda, and SNS are not part of V2's selected deployment.

Use outbound Pi connections without requiring a public home API or router port
forwarding. The dashboard is anonymously readable with throttling. Ingestion and
administration remain authenticated. For the VPS option, Tailscale supports
private administration and optional home-network diagnostics. See the
[public access design](public-access.md) for the selected hostname and proxy stack.

Heartbeats must include acquisition freshness and storage health. A running process
or MQTT connection alone does not prove valid measurements. Evaluate missing
heartbeats on a timer even when no messages arrive.

Without independent home power or internet signals, report an unreachable
installation rather than claiming to distinguish Pi failure, router failure,
internet outage, and power loss. Monitoring the remote monitor requires an
independent check or an explicitly accepted blind spot.

## Alert behavior

Persist incident state with pending, firing, and resolved phases. Use configurable
debounce, hysteresis, reminders, retries, and one recovery notification per
incident. Separate notification delivery retries from incident evaluation.
Suppress chiller-inference alerts when their inputs are stale while reporting
the missing-data incident.

The [alert matrix](alerts.md) specifies temperature, missing-report/component,
storage, and clock incidents, with exact continuity, correlation, retry,
maintenance, and restart behavior. Cooling-effectiveness and cycling diagnosis
remain disabled until a measured chiller baseline exists. Camera errors affect
camera status and do not generate Pushover in V1.

### Water-temperature alert thresholds

These are owner-selected operating limits, not a veterinary assessment.

| Incident | Approved trigger boundary | Approved persistence | Approved recovery boundary |
| --- | --- | --- | --- |
| High water temperature | Corrected temperature > 20.5 degrees Celsius | 60 seconds | Corrected temperature <= 20.0 degrees Celsius |
| Low water temperature | Corrected temperature < 14.0 degrees Celsius | 5 minutes | Corrected temperature >= 14.5 degrees Celsius |

The owner approved the persistence periods and recovery boundaries, and requires
sixty seconds of consecutive valid readings across the recovery boundary before
resolving a temperature incident.
At exactly 20.5 or 14.0 degrees Celsius, do not start a new incident. An already
firing incident remains open until its recovery condition is met. High-temperature notifications use high priority and
20-minute reminders; other incidents use normal priority and recovery notices.

Approved water-sensor sampling is every ten seconds, independent of five-second
Shelly polling. A pending threshold timer requires fresh, valid consecutive
observations spanning the chosen duration; reset it on invalid or stale data.
Do not resolve an existing incident from missing readings or a calibration change
alone. Report loss of valid temperature separately.

The approved persistence periods are evaluation windows, not guaranteed delivery
times. Remote reporting cadence, transport, evaluation scheduling, and notification
delivery add latency and must be included in the final alert-delay budget.

Pushover emergency acknowledgement/repetition is not selected. Other incidents
use normal priority and twenty-minute reminders; private maintenance windows
have a two-hour maximum with explicit renewal, as defined in the alert matrix.

## Design package and commissioning gates

- [Decision register](decisions.md): approved requirements and engineering defaults.
- [OpenAPI YAML](../api/openapi.yaml): local/public reads, telemetry ingestion,
  anonymous viewer sessions, device camera demand/upload, and private health.
- [Data model](data-model.md): persistence, time/quality, sync, retention and loss.
- [Alert matrix](alerts.md): exact incident and notification behavior.
- [Camera design](camera.md): H.264/HLS, resource/traffic/session limits.
- [Operations](operations.md): runtime inventory, proposed sensor pin mapping,
  credential/TLS setup, backup/recovery and commissioning record.
- [Implementation plan](implementation-plan.md): phases, unit/contract tests and
  real-device acceptance gates.

Hardware validation is not complete: verify actual sensor IDs/addresses, camera
cable/capture performance, ARMv6 toolchain and SQLite, Shelly/chiller ratings,
thermostat probe placement, power-state baseline, and UPS coverage/runtime before
connecting and accepting the installation. Calibration remains explicitly deferred.

## Sources

Reviewed on 2026-12-18:

- [Raspberry Pi Zero specifications](https://www.raspberrypi.com/documentation/computers/zero.html).
- [Go on ARM](https://go.dev/wiki/GoArm).
- [Shelly EM Mini Gen4](https://kb.shelly.cloud/knowledge-base/shelly-em-mini-gen4).
- [Shelly EM Mini Gen4 RPC components](https://shelly-api-docs.shelly.cloud/gen2/Devices/Gen4/ShellyMiniEMG4/).
- [EM1 measurement interface](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/EM1/).
- [EM1Data energy and history interface](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/EM1Data/).
- [Shelly MQTT](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/Mqtt/).
- [AWS IoT MQTT](https://docs.aws.amazon.com/iot/latest/developerguide/mqtt.html).
- [AWS IoT lifecycle events](https://docs.aws.amazon.com/us_en/iot/latest/developerguide/life-cycle-events.html).
- [Pushover API](https://pushover.net/api).
