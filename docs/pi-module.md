# Pi Monitoring Service

Status: Software implemented and tested on the development host. Production
acceptance is blocked on the real Pi, its ARMv6 C toolchain/sysroot, OS image
identity, sensor/Shelly commissioning, and the 24-hour acquisition soak. The VPS
and camera agent are separate deliveries. No deployment has been performed.

For physical pin assignments, resistor placement, interface setup, and fault
behavior, see [Sensor wiring and verification](sensor-wiring.md).

## Runtime behavior

`cmd/axocare-pi` runs acquisition, SQLite, diagnostics, maintenance, and telemetry
workers in one process. It never switches GPIO outputs or controls the chiller.

- DS18B20 water and AHT20/BMP280 ambient acquisition run every ten seconds.
  A two-second acquisition deadline preserves valid water data when ambient
  acquisition fails. One physical hardware call can remain outstanding per
  adapter; a hung kernel read does not create more calls on subsequent ticks.
- Shelly `EM1.GetStatus?id=0` runs every five seconds. `EM1Data.GetStatus?id=0`
  runs every minute. Each request has a two-second deadline. Only read RPCs are
  used. Unscheduled energy readings are unavailable in telemetry, rather than
  copied from the last counter. Local current/history queries distinguish those
  placeholders from real failed energy attempts.
- Sensor records include raw and effective water temperature with zero correction
  and `uncalibrated-v1`. No calibration or power-state baseline is inferred.
- Linux kernel NTP status and two coherent clock checks establish UTC trust.
  Clock checks occur every thirty seconds. A wall/monotonic discrepancy over five
  seconds resets trust. Unknown-UTC records are immutable and excluded from
  time-based diagnostic history. Non-Linux development runs keep clock uncertain.
- SQLite uses a serialized connection, WAL, FULL synchronization, foreign keys,
  a five-second busy timeout, and incremental vacuum. Observation timestamps
  retain nanosecond precision; queue administrative times use milliseconds. Sample and outbound record
  insertion share one transaction. The database binds to one installation identity and rejects identity changes.
  Migration checksums reject incompatible stores.
  No destructive migration exists in this first version.
- Current-value queries distinguish latest attempts from last-good values and
  use process-monotonic age. Old-process readings remain stale. Water/ambient
  become stale after twenty seconds, instantaneous power after fifteen seconds,
  and the minute energy counter after 120 seconds. An actual failed attempt
  immediately makes its last-good value stale.
- Diagnostics expose only `/api/v1/current`, `/api/v1/history`, and
  `/internal/health`. Raw history is limited to two hours, 2,000 points, and the
  retained thirty days; aggregate requests return 422. Internal health checks the
  actual peer address, including when measurement routes bind to a LAN interface.
- HTTPS telemetry runs every thirty seconds with one request in flight and a
  ten-second deadline. Immutable batch bytes survive restart and lost responses.
  Live health takes precedence over replay, which is limited to four requests
  per minute. A rolling twelve-request limit covers all outbound attempts.
- Network errors use exponential jittered retry capped at five minutes. HTTP 429
  honors `Retry-After`. Authentication failure suspends uploads until restart
  after credential correction. Other permanent rejections quarantine their batch
  without blocking new data. Quarantine inspection uses private local SQLite;
  automatic/operator rebatching of quarantined data is not exposed as an API.
- A complete validated application ACK retires queue entries while retaining
  local history. Retention rejection retires only listed members, records loss,
  and releases the valid remainder into a new batch. Replayed data keeps its
  original time and cannot claim current health at the receiver.
- Runtime write failures leave health reporting available through a bounded,
  in-memory, empty report with `storage_writable=false`. Such a report never
  acknowledges unpersisted measurements. Database open/migration failures prevent
  process startup and rely on systemd restart plus remote silence detection.

## Storage and resource limits

Queue counters are transactionally maintained, and latest/history lookups use
indexes. Diagnostics have one-second query deadlines; maintenance has a six-second
deadline and prunes at most 500 samples per minute.

Defaults are thirty days of raw data, 2 GiB of unique queued sample payload,
8 GiB of database/journals, and 2 GiB of free-space reserve. A warning begins at
6 GiB of database/journals. Retention removes acknowledged history first under
storage pressure; dropping queued records is a last resort and records the lost
boot/sequence/time range and persistent count. File pages are reused and reclaimed
incrementally. These budgets are pressure thresholds with bounded maintenance,
not filesystem quotas; acquisition can temporarily exceed a threshold between
maintenance ticks. There is no camera workload in this service to stop or shed.

The unit sets a 96 MiB memory soft limit and 160 MiB hard limit. Validate these on
the Zero under load. Logs use journald; `deploy/journald-axocare.conf` provides
100 MiB/seven-day host-wide limits and requires review on a shared host.

## Development verification

Use the pinned Go version in `go.mod`; SQLite compilation requires a C compiler.

```sh
python3 -m venv /tmp/axocare-dev
/tmp/axocare-dev/bin/pip install -r requirements-dev.txt
/tmp/axocare-dev/bin/python scripts/validate-api.py
go test -race ./...
go vet ./...
pre-commit run --all-files
make build
dist/axocare-pi -sqlite-smoke /tmp/axocare-disposable-smoke.db
```

Smoke mode refuses existing paths. It migrates a new disposable database,
atomically stores a sample and queue entry, reads them, checks integrity, closes,
reopens, and checks integrity again. It does not open sensor devices or contact
remote services. Unit tests use temporary SQLite databases, fake sensor buses,
and a TLS test server implementing telemetry acknowledgements and failures.
Before a first commit, include new files in the pre-commit invocation as well.

## ARMv6 build and installation

1. Record the actual compatible 32-bit Lite image URL and checksum, compiler
   identity/checksum, and sysroot checksum in `build/manifest.yaml`. Null fields
   deliberately mean unverified; no production artifact is certified yet.
2. On the development/build host, supply a matching ARMv6 hard-float compiler and
   Raspberry Pi OS sysroot. ARMv7 libraries are not compatible just because the
   compiler accepts `-march=armv6`. Do not use the obsolete Raspberry Pi tools
   repository without validating its libraries against the selected OS.

   ```sh
   AXO_CC=/opt/armv6/bin/arm-linux-gnueabihf-gcc \
   AXO_SYSROOT=/opt/axocare/pi-sysroot \
   AXO_RELEASE=v0.1.0 \
   ./build/pi-armv6.sh
   ```

3. Inspect the resulting ELF architecture, dynamic loader, and library versions.
   Copy the artifact to the real Zero and run the disposable SQLite smoke test.
   Record the artifact hash and output. A CGO-disabled build contains the driver's
   nonfunctional SQLite stub and is never a substitute for this gate.
4. After this gate, commission 1-Wire, I2C, sensor identities, and actual Shelly
   read-only RPC payloads. The initial client expects read RPCs accessible on the
   trusted LAN; device-side digest authentication is not implemented. A 401 must
   be resolved in device provisioning before acceptance.
5. Create an `axocare` system account/group on the Pi, add it to `i2c`, and install
   the binary at `/usr/local/bin/axocare-pi`. Install `deploy/pi.example.yaml` as
   `/etc/axocare/pi.yaml`, root-owned with group `axocare` and mode 0640. Replace
   placeholder identities/addresses; do not use automatic sensor discovery.
6. Provision a separate device token on the receiver, then install its matching
   value in `/etc/axocare/device.token`, owned by `axocare` with mode 0400.
   Keep `/etc/axocare` root-owned and non-writable by the service. The production
   endpoint requires a publicly trusted TLS certificate; TLS checks remain on.
7. Validate with `axocare-pi -config /etc/axocare/pi.yaml -check-config`. Install
   the supplied unit, review the host log limits, then reload systemd and enable
   `axocare-pi`. systemd creates `/var/lib/axocare` privately. If the bus path
   differs, update both configuration and the unit's `DeviceAllow` entry.
8. Keep loopback binding. If LAN reads are explicitly required, set `allow_lan`,
   choose a literal bind address, and restrict access with the Pi firewall before
   enabling it. `/internal/health` remains accessible only from loopback.

Install/build commands are operator instructions, not actions performed during
this implementation. The fake receiver validates the uploader until the actual
VPS ingestion service is available.

## Commissioning record

Record each result with timestamp, release identity, and operator:

| Check | Required evidence | Status |
| --- | --- | --- |
| OS/build | Image, compiler, sysroot and executable checksums | Pending |
| ARMv6 SQLite | Native Zero smoke test and process restart | Pending |
| Water | Exact sensor ID, CRC, stable readings, zero correction | Pending |
| Ambient | Bus/addresses, module ratings, AHT/BMP independent failure | Pending |
| Shelly | Firmware, observed RPC payloads, W/A/V/Wh units and reset behavior | Pending |
| Clock | Unsynchronized boot, NTP acquisition, clock-jump recovery | Pending |
| Network | Outage, fresh reconnect, immutable retry and backlog drain | Pending |
| Storage | Pressure/pruning, interrupted write, reboot recovery | Pending |
| Resources | 24-hour soak, CPU/RAM/Wi-Fi/disk and timing measurements | Pending |
| Power | UPS coverage/runtime and restart | Pending |

Do not enable baseline-dependent chiller diagnostics or claim production
acceptance until the relevant evidence exists. Camera coexistence and VPS
notification acceptance belong to their later delivery gates.

## Adapter references

- [Shelly EM1 measurements](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/EM1/).
- [Shelly EM1Data counters](https://shelly-api-docs.shelly.cloud/gen2/ComponentsAndServices/EM1Data/).
- [Bosch BMP280 compensation reference](https://www.bosch-sensortec.com/media/boschsensortec/downloads/datasheets/bst-bmp280-ds001.pdf).
- [AHT20 manufacturer datasheet](https://cdn-shop.adafruit.com/product-files/4566/4566_AHT20.pdf).
