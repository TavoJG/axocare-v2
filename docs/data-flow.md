# API Placement and Data Flow

Status: Explanation of the selected architecture; exact contracts and resource
limits must be specified in OpenAPI YAML before implementation.

## Service placement

| Location | Process and API | Database and responsibility |
| --- | --- | --- |
| Pi Zero W | Local Go service with acquisition, read-only diagnostic API, and uploader | Local SQLite stores measurements and durable pending uploads |
| DigitalOcean VPS | Remote Go service behind nginx and Let's Encrypt | Separate SQLite stores replicated readings, summaries, health, incidents, and notification state |
| Browser | Public dashboard served by the VPS | Reads the public VPS API; never queries the Pi for measurement history |

The two Go applications can share contract and domain packages, but have different
runtime responsibilities and are deployed independently. The Pi's API is not the
public dashboard backend and does not need public HTTPS exposure, router port
forwarding, or a Tailscale client installed on the Pi Zero.

The VPS exposes anonymous bounded read operations and separately authenticated
ingestion operations. Public visitors cannot submit measurements, change settings,
or read ingestion credentials. Private administrative access remains on Tailscale.

```mermaid
flowchart LR
    Sensors[DS18B20 and AHT20/BMP280] --> Local[Local Go acquisition]
    Shelly[Shelly local HTTP] --> Local
    Local --> DB[Pi SQLite and outbound queue]
    DB --> Sender[Background uploader]
    Sender -->|Authenticated HTTPS batch every 30 seconds| VPS[nginx and remote Go ingestion]
    VPS --> Remote[VPS SQLite]
    VPS -->|Acknowledge durable acceptance| Sender
    Browser[Public dashboard] -->|HTTPS read queries| Reads[VPS public API]
    Remote --> Reads
    Remote --> Monitor[Remote evaluator and timers]
    Monitor --> Pushover[Pushover]
```

## Normal reporting

1. Read water and ambient sensors every ten seconds, and the Shelly every five
   seconds. Store independent observation timestamps and quality states.
2. Atomically persist the local observations and outbound queue records. Remote
   networking must not block acquisition.
3. Every thirty seconds, the uploader sends a bounded HTTPS batch to
   `axocare.example.com`, using a dedicated device credential in an authorization
   header. Validate the VPS TLS certificate and never place the credential in a
   URL or dashboard bundle.
4. Include stable sample and batch identifiers, the intermediate observations,
   and current acquisition/storage health. A healthy thirty-second window
   normally contains three combined water/ambient records and six power records.
5. The VPS validates identity and schema, rejects invalid data, deduplicates
   previously accepted records, and commits accepted data and state. Return an
   application acknowledgement only after durable acceptance.
6. The Pi marks acknowledged records as synchronized while preserving local
   readings according to the separate local retention policy.
7. The remote evaluator processes fresh observations and periodic silence checks.
   It sends Pushover alerts even when the home network has stopped reporting.

Dashboard requests query only the VPS store. Keeping an external copy makes
history available during a Pi failure or home-network outage, with explicit age
and stale indicators rather than falsely displaying old readings as current.

## Failed connections and replay

If the VPS or home internet is unavailable, continue collecting locally and keep
unacknowledged records in the durable queue. Retry with bounded exponential
backoff and jitter. A lost HTTP response can mean the VPS accepted the batch;
resend with the same identifiers so retries do not duplicate measurements.

After reconnection, prioritize a fresh health/report batch and replay historical
data at a bounded rate. Replay must preserve observation time and must not count
as current liveness or trigger alerts for already-ended historical excursions.
Permanent schema rejection, queue capacity, retention, maximum batch size, and
overflow behavior need explicit implementation rules rather than infinite retries.

## Transport review: HTTP/JSON versus gRPC

The owner accepted HTTPS with JSON batches for this version after reviewing gRPC.
gRPC is not part of the selected implementation.

One device reports every thirty seconds, and network acknowledgements represent
durable application acceptance rather than a need for continuous bidirectional
streaming. HTTP/JSON fits the public browser API, standard nginx proxying, manual
diagnostics, and the project's OpenAPI-first workflow. Reuse HTTP connections;
periodic reporting does not require a new TLS handshake for every batch.

gRPC offers generated service/client contracts, Protocol Buffers by default, and
unary and streaming RPCs. It is technically viable between Go applications, but
would add a protobuf service contract and generation/tooling alongside OpenAPI
for public HTTP APIs. Browser access would need a suitable bridge/client path,
such as gRPC-Web, if gRPC were also exposed to the dashboard. Using gRPC only for
ingestion would avoid that browser issue but retain two API contract formats.

Both approaches still need persistent queues, stable identifiers, deduplication,
deadlines, backoff, schema evolution, and application-level acknowledgement after
database commit. gRPC transport success does not replace these requirements.
No relative CPU/RAM or bandwidth performance claim has been validated on this Pi.

Reconsider gRPC if measured serialization cost, substantially higher telemetry
volume, multiple internal services, or a genuine bidirectional streaming need
justifies it. Do not send camera frames through the measurement RPC path.

## Camera traffic is separate

On-demand camera demand/control and video upload use separate bounded operations.
Do not put frames in measurement batches or use the thirty-second telemetry
cadence as the video rate. The [camera design](camera.md) and
[OpenAPI contract](../api/openapi.yaml) specify independent demand, viewer leases,
and H.264 upload/HLS relay. Camera upload must not starve measurement reporting.

## Local hardware and operating system

The owner selected the available 128 GB microSD and Raspberry Pi OS Lite 32-bit.
Use an image explicitly compatible with the original Zero W.
Select the actual image and validate ARMv6 dependencies and OV5647 capture before
implementation acceptance. No OS installation or card formatting is authorized
by this documentation session.

Card capacity is ample relative to the estimated measurement dataset, but it is
not a reason for unbounded storage. Define local SQLite, queue, journal, logs,
camera temporary storage, and free-space reserves independently. Card endurance
and power-loss behavior remain commissioning concerns.

## Source

- [Raspberry Pi OS architecture and editions](https://www.raspberrypi.com/documentation/computers/os.html).
- [gRPC core concepts and service contracts](https://grpc.io/docs/what-is-grpc/core-concepts/).
- [gRPC-Web browser client support](https://github.com/grpc/grpc-web).
