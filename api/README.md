# API Design Contract

[openapi.yaml](openapi.yaml) is an OpenAPI 3.0.3 design contract. It defines thirteen
operations across eleven paths, including public/local reads, authenticated
telemetry and camera device operations, anonymous viewing sessions, HLS media,
and loopback-only health. The Pi implements current/raw-history reads and local
health. VPS operations remain planned; the Pi implements only their telemetry
client. Local freshness and minute energy-counter behavior are explicit in the
contract.

The document is validated with `openapi-spec-validator`. The sample telemetry
request and acknowledgement in [examples](examples/) are checked against their
component schemas with the OpenAPI 3.0 schema validator. These YAML examples
represent JSON objects on the wire; they are illustrative, not captured hardware
measurements or real credentials.

Cross-field constraints remain normative in the [data model](../docs/data-model.md):
the combined array limit, device binding, timestamp eligibility, duplicate-content
conflicts, calibration versions, unit-specific value ranges, and database-commit
acknowledgement require application validation. Schema conformance alone does not
prove correct behavior or a working deployment.

Only read routes are shared with the Pi diagnostic API. Incident, ingestion, and
camera relay operations belong to the VPS. nginx publishes the explicit public
API/static allowlist and must not proxy `/internal/health` or host administration.
Anonymous camera session creation is an explicit exception to public read-only
measurement access: it changes only an ephemeral viewing lease, not aquarium
configuration, physical equipment, or stored measurements.

Update the specification before implementing or changing any endpoint. Add happy
path and relevant edge-case unit/contract tests as described in the
[implementation plan](../docs/implementation-plan.md).
