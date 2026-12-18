# Public Dashboard Access

Status: DigitalOcean, nginx, Let's Encrypt, public reading, hostname, and
Cloudflare DNS-only approved. Limits are implementation defaults to validate.

Updated: 2026-12-18.

## Confirmed requirements

- The dashboard and its read-only history are accessible without sign-in or VPN.
- Apply throttling to public requests.
- Keep device ingestion authenticated and administration restricted separately.
- Use the owner's existing domain, `example.com`, registered with Cloudflare.
- Use DNS-only records; Cloudflare does not proxy application traffic.
- The home Pi 4 is a Tailscale subnet router and DNS server.
- Complete documentation before application or deployment implementation.

## Selected VPS stack

The owner selected **DigitalOcean, nginx, and Let's Encrypt certificates**. nginx
includes the `limit_req` module for request throttling, alongside static asset
serving and reverse proxying. Use Certbot to automate certificate renewal and
reload nginx after a successful renewal.

The owner also selected public on-demand camera video. The diagram below describes
dashboard and telemetry traffic. The owner selected DNS-only hosting, including
direct video delivery. See the [camera design](camera.md).

Caddy was considered but not selected. With standard Caddy,
place rate limiting in the Go application; the documented `rate_limit` handler is
a non-standard module requiring a custom build. Avoid assuming it is included
in the ordinary Caddy binary. Application query and concurrency budgets are
required with either proxy.

Selected hostname: `axocare.example.com`. Place the frontend and public API on the
same origin. No DNS records, certificates, cloud resources, or configuration
files have been created by this design work.

```mermaid
flowchart LR
    Browser[Public browser] -->|Direct HTTPS| Nginx[nginx and Let's Encrypt]
    Pi[Pi Zero with device credential] -->|Direct HTTPS| Nginx
    Nginx --> Assets[Static dashboard]
    Nginx --> Reads[Go public read handlers]
    Nginx --> Ingest[Go authenticated ingestion]
    Admin[Authorized Tailscale device] --> TS[VPS Tailscale administration]
```

With DNS-only records, Cloudflare resolves the name to the VPS address but does
not carry application traffic. nginx terminates public HTTPS and applies request,
connection, and query limits. Dashboard and video can use the same origin with
separate route policies; a second media hostname is optional. Public DNS exposes
the VPS address, and no Cloudflare proxy protection is provided.

Issue and renew Let's Encrypt certificates with Certbot HTTP-01 on reachable
port 80. The challenge path remains accessible while other HTTP redirects to
HTTPS. No Cloudflare API token is needed. Verify renewal in the deployment
runbook; DNS-01 is a future alternative if requirements change.

Cloudflare proxying remains an alternative for dashboard/data protection and
caching, not a required component. If chosen later, use Full (strict), restrict
that virtual host to Cloudflare sources, and maintain trusted IP ranges. Video
would need separate direct delivery or an appropriate paid video service. Keep
private administrative access through Tailscale with either approach.

## Client identity and throttling

For direct hosting, use the actual connection IP and do not trust visitor-supplied
forwarded-IP headers. If Cloudflare proxying is selected, restore `CF-Connecting-IP` only when the
connection originates from trusted Cloudflare ranges. Strip or replace forwarded
identity headers before proxying to Go. Go trusts only the local proxy; direct
backend ports are not publicly reachable. Never treat arbitrary client-supplied
forwarded headers as proof of visitor identity.

Initial limits to validate against real dashboard behavior:

| Request group | Proposed sustained limit | Proposed burst | Notes |
| --- | --- | --- | --- |
| Current values and public status | 60 requests/minute per client IP | 10 | Dashboard refresh initially every 30 seconds |
| History queries | 12 requests/minute per client IP | 4 | Bound time ranges and returned points |
| Device telemetry ingestion | 12 requests/minute per authenticated device | 12 | Normal reports are 2/minute plus at most 4 replay batches/minute |

Use HTTP 429 with a documented retry delay for rate rejection. Configure nginx's
response status explicitly rather than relying on its default rejection code.
The browser and Pi must back off instead of retrying immediately. Apply a coarse
unauthenticated ingress limit before device authentication, with device-aware
quotas in Go afterward. Keep public-read quotas separate from ingestion so browser
traffic cannot consume the device's quota.

Camera demand polling has a separate per-device limit of eighteen requests/minute
with burst three; new camera upload requests have a separate limit of two/minute.
Viewer admission, lease renewal and media limits are specified in the
[camera design](camera.md). Anonymous session creation permits ephemeral viewing,
never device ingestion or physical actuation.

Use bounded limiter state and expiry so arbitrary IP addresses cannot create
unlimited memory use. Include a global concurrent-query budget and read timeouts
to protect SQLite and preserve acquisition/notification work. Start with four
concurrent public history queries, five-second read deadlines, and an 8 MiB,
128-entry history cache with thirty-second TTL. Bound application limiter state
to 4,096 entries with two-minute expiry; nginx also uses a fixed-size rate zone.
Validate these defaults with load measurement. An IP limit alone cannot
prevent distributed traffic from saturating the server.

Do not apply API quotas indiscriminately to every static image, script, or style.
Cache versioned assets for long periods, refresh HTML appropriately, and cache
eligible public history responses briefly with keys including normalized query
parameters. Do not cache current values, ingestion, credentials, camera capabilities,
or administrative responses. Camera playlists and segments use private/no-store;
all responses preserve observation time and freshness.

Cloudflare is an optional additional enforcement layer. Do not rely on paid or
plan-specific rate rules without confirming availability. Avoid interactive bot
challenges for machine ingestion; retain its credential and origin-side limits.

## Public data contract

Publish aquarium and ambient measurements, chiller electrical values, timestamps,
quality indicators, and a coarse monitoring status needed by the dashboard.
The allowlisted fields are specified in the [OpenAPI contract](../api/openapi.yaml).

Exclude credentials, home network addresses, device serials, detailed internal
health payloads, logs, raw exceptions, and operational configuration. Public
reading does not authorize configuration changes, incident acknowledgement,
calibration changes, or data writes.

Return a maximum of 2,000 chart points per query. Select coarser output
for long spans, preserving min/max and coverage, rather than returning all raw
samples. The [data model](data-model.md) and OpenAPI specify supported spans and
resolutions; no unbounded export or pagination is included in V1. Limit decoded
measurement JSON responses to 1 MiB and return a stable error for unsupported
ranges. Media uses its own separate byte limits.

## Cost and verification

The existing hosting estimate assumes light viewing. Public traffic can exceed
that assumption; throttling is not a monthly cost cap. The registered domain avoids
a new domain purchase, but renewal and any selected Cloudflare paid features
remain separate expenses.

Acceptance checks must cover real visitor-IP restoration, forged headers, limits
and bursts, independent ingestion quotas, 429 backoff, bounded history queries,
cache freshness, anonymous read access, authenticated writes, origin restrictions,
certificate renewal, and continued monitoring during public-read load.

## Sources

- [nginx request limiting](https://nginx.org/en/docs/http/ngx_http_limit_req_module.html).
- [Caddy rate-limit module status](https://caddyserver.com/docs/modules/http.handlers.rate_limit).
- [Cloudflare Full strict TLS](https://developers.cloudflare.com/ssl/origin-configuration/ssl-modes/full-strict/).
- [Cloudflare client IP headers](https://developers.cloudflare.com/fundamentals/reference/http-headers/).
- [Certbot Cloudflare DNS plugin](https://certbot-dns-cloudflare.readthedocs.io/en/stable/).
