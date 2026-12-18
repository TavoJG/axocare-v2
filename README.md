# Axocare V2

Axocare V2 is a planned system for monitoring aquarium water temperature,
ambient temperature and humidity, and an external chiller's electrical usage.
It replaces the monitoring functionality of `../axocare-control` and does not
control relays or the chiller.

## Selected architecture

- Raspberry Pi Zero W 1.1 for local sensor acquisition and storage.
- One aquarium with a DS18B20 water sensor and an AHT20/BMP280 ambient module.
- Shelly EM Mini Gen4 for chiller electrical telemetry.
- One local Go service with SQLite and a read-only REST API.
- Shelly acquisition over local HTTP every 5 seconds, sensor readings every
  10 seconds, and outbound telemetry every 30 seconds.
- DigitalOcean VPS with Go, SQLite, nginx, and Let's Encrypt at `axocare.example.com`.
- Public read-only dashboard with throttling; Pushover notifications.
- OV5647 5 MP public on-demand H.264/HLS video, 640 x 480 at 5 fps.
- Cloudflare DNS-only; no independent VPS watchdog in V1.

## Design documentation

- [Architecture and design package](docs/design.md)
- [External monitoring and infrastructure comparison](docs/external-monitoring.md)
- [Monthly hosting cost estimate](docs/cost-estimate.md)
- [Public dashboard, Cloudflare, HTTPS, and throttling](docs/public-access.md)
- [Approved decisions and remaining work](docs/decisions.md)
- [Camera hardware and on-demand delivery](docs/camera.md)
- [External database backup and recovery](docs/backups.md)
- [API placement and Pi-to-VPS data flow](docs/data-flow.md)
- [Deferred independent watchdog](docs/watchdog.md)
- [OpenAPI contract](api/openapi.yaml)
- [Data model and synchronization](docs/data-model.md)
- [Alert state machine](docs/alerts.md)
- [Deployment and recovery](docs/operations.md)
- [Phased implementation and acceptance](docs/implementation-plan.md)

The V1 design is specified for phased implementation with explicit hardware
acceptance gates. Sensor/camera commissioning and ARMv6 build verification remain.
AI features and import of the previous project's history are out of scope.
No application code or deployment configuration has been implemented.

The REST interface is specified in OpenAPI YAML before endpoint implementation.
Implementation must include happy-path unit tests and relevant edge cases,
following `AGENTS.md`.

## License

MIT
