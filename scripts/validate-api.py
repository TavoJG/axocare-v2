"""Validate the OpenAPI document and illustrative telemetry payloads."""
from pathlib import Path

import yaml
from openapi_schema_validator import OAS30Validator
from openapi_spec_validator import validate

root = Path(__file__).resolve().parent.parent
spec = yaml.safe_load((root / "api/openapi.yaml").read_text())
validate(spec)
for filename, schema_name in (
    ("telemetry-live.yaml", "TelemetryBatch"),
    ("telemetry-ack.yaml", "BatchAck"),
):
    payload = yaml.safe_load((root / "api/examples" / filename).read_text())
    schema = {"$ref": f"#/components/schemas/{schema_name}", "components": spec["components"]}
    OAS30Validator(schema).validate(payload)
print("OpenAPI and telemetry examples are valid")
