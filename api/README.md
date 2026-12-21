# API Contract

OpenAPI YAML defines the current Pi-hosted read/dashboard and local camera
interfaces before implementation. Root and embedded assets, current/history and
sanitized incident reads are served locally. The separate camera service handles
same-origin viewing sessions and HLS media; internal health is not public.

Legacy device ingestion, camera demand and stream upload operations are marked
deferred/deprecated reference contracts and are not served in local-only mode.
AWS is a documentation TODO. Public-origin DNS uses direct HTTPS to the Pi.

Validate the document and examples with scripts/validate-api.py using the pinned
Python requirements. HTTP/unit tests cover real handler behavior and boundaries.
See [data model](../docs/data-model.md), [alerts](../docs/alerts.md) and
[camera](../docs/camera.md) for temporal, retention and resource constraints.
