# Axocare V2

Axocare V2 is a planned system for monitoring aquarium water temperature,
ambient temperature and humidity, and an external chiller's electrical usage.
It replaces the monitoring functionality of `../axocare-control` and does not
control relays or the chiller.

## Proposed architecture

- Raspberry Pi Zero W 1.1 for local sensor acquisition and storage.
- One aquarium with a DS18B20 water sensor and an AHT20/BMP280 ambient module.
- Shelly EM Mini Gen4 for chiller electrical telemetry.
- Go service with SQLite and a read-only REST API.
- External monitoring and notifications, with infrastructure to be selected.

## Design documentation

- [Architecture and open decisions](docs/design.md)

This repository is currently in the design phase. Camera and dashboard scope,
Shelly integration, remote infrastructure, and alert policies remain under discussion.
No application code or deployment configuration has been implemented.

The REST interface will be specified in OpenAPI YAML before endpoint implementation.
Implementation must include happy-path unit tests and relevant edge cases,
following `AGENTS.md`.

## License

MIT
