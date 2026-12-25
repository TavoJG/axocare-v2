# Axocare V2

Axocare monitors one aquarium's water temperature, ambient temperature/humidity,
and a Peltier chiller's electrical usage. It never actuates relays or controls the
chiller thermostat.

## Current architecture

- Dedicated Raspberry Pi 4 Model B and the USB webcam already used in V1.
- Go acquisition, local SQLite, public read-only API, embedded dashboard, and
  local Pushover alert evaluation/delivery.
- DS18B20 water sensor and AHT20/BMP280 ambient module, sampled every 10 seconds.
  Shelly acquisition is explicitly deferred for this installation; its existing
  adapter can be enabled later after commissioning.
- Thirty days of detailed readings and one year of UTC minute summaries on the Pi.
- nginx and Let's Encrypt at `axocare.example.com`, with Cloudflare DNS-only DDNS.
  Forward HTTPS and the HTTP ACME challenge path from the owner's public address.
- Separate on-demand USB H.264/HLS service, initially 640 x 480 at 5 fps, with five
  viewers, five-minute sessions, and a persistent 100 GiB/month camera payload budget.
- Pushover temperature and sensor alerts originate on the Pi, with durable local
  incident state, retries, reminders, and recovery. Credentials stay on the Pi.
- AWS monitoring is **on standby, documentation TODO only**. No VPS is needed for
  this topology. Pi/internet outages currently have no independent notification.
- The example sets `shelly_enabled: false` to omit power polling/alerts and hide
  the power card. `upload_enabled: false` selects local-only operation: local writes create no
  new remote queue. Existing queued records are preserved, not falsely acknowledged.

## Implementation and acceptance

Local acquisition, aggregate history, incident API, dashboard, local alerts,
on-demand camera service, and deployment/backup/DDNS templates are implemented.
Software tests run on the development host. No Pi, router, DNS record, certificate,
or AWS resource is provisioned automatically by this repository. A manually
commissioned Pi has verified acquisition, HTTPS, DDNS and a Pushover setup test;
see the [sanitized commissioning record](docs/commissioning-pi4.md).

Production acceptance still requires the actual Pi OS/toolchain, RAM/storage/power
inventory, camera-format and encoder checks, sensor commissioning, external HTTPS
and TLS-renewal tests, real Pushover delivery, backup restore, and a 24-hour soak.
See [Pi 4 deployment and acceptance](docs/operations.md).

All domains, addresses and sensor IDs in public examples are placeholders.
Replace `axocare.example.com` consistently in the application/camera settings,
nginx files, certificate commands and DDNS configuration before deployment.
Keep installation-specific configuration, credentials and operational notes
outside version control; ignored local paths are listed in `.gitignore`.

The spec-driven REST contract is [OpenAPI YAML](api/openapi.yaml). Define or update
that contract before implementing endpoints. Legacy remote ingestion/camera upload
operations remain marked deferred/deprecated; the local server does not serve them.

## Dashboard history

The dashboard shows separate water temperature, room temperature, and room humidity
charts. Each chart has its own time range (X axis) and optional minimum and maximum
for its vertical axis. Leave a limit blank to calculate it from the observations,
or select **Auto scale** to clear both limits. Limits remain in effect during
refreshes until the page is reloaded. Missing observations remain visible as gaps;
axis adjustments do not change sensor readings or alert thresholds. Time labels use
the browser's local timezone.

Display preferences offer **System** (the default), **Light**, and **Dark**
appearance. System follows the operating system automatically. Select **°C** or
**°F** to convert temperature readings, chart axes, and the displayed water alert
limits. Existing manual axis limits convert with the selected unit. Humidity stays
in percent, and stored measurements and alert evaluation remain in Celsius.
Appearance and temperature units are saved locally in the browser when storage is
available; blocked storage does not prevent using the controls.

## Development

Use the Go version pinned in `go.mod`, a C compiler for SQLite, and Node 20+ for
the dashboard tests. Build frontend
assets off-device; the dashboard is embedded and has no runtime Node dependency.
It vendors the BSD-licensed HLS.js 1.7.5 light player for browsers requiring MSE.

```sh
python3 -m venv /tmp/axocare-dev
/tmp/axocare-dev/bin/pip install -r requirements-dev.txt
PATH=/tmp/axocare-dev/bin:$PATH make check
make build
dist/axocare-pi -sqlite-smoke /tmp/axocare-disposable-smoke.db
```

`make check` validates OpenAPI/examples, runs Python operations tests, `go vet`, Go
race tests, and pre-commit hooks. Include new files in the pre-commit invocation
before their first commit. Hardware checks are separate from unit tests.

## Documentation

- [Design](docs/design.md) and [decisions](docs/decisions.md).
- [Data model](docs/data-model.md), [data flow](docs/data-flow.md), and [alerts](docs/alerts.md).
- [Public access](docs/public-access.md), [camera](docs/camera.md), and [operations](docs/operations.md).
- [Backups](docs/backups.md) and [Pi service](docs/pi-module.md).
- [Implementation acceptance](docs/implementation-plan.md).
- [Deferred external monitoring TODO](docs/external-monitoring.md#todo-resume-aws-external-monitoring).
- [Sensor wiring](docs/sensor-wiring.md) and [reference hosting estimates](docs/cost-estimate.md).

AI and importing previous history remain out of scope. Calibration remains at zero
until separately validated. New baselines for chiller-state inference still require
commissioning.

## License

MIT. The embedded HLS player has its own [BSD license](internal/dashboard/HLS-LICENSE.txt).
