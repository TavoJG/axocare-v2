# Pi Dashboard, DDNS and Public HTTPS

The dedicated Pi 4 serves the read-only dashboard, bounded measurement/history
queries and sanitized local incident history. A separate loopback camera service
serves session/media routes. Both share `https://axocare.example.com` through nginx.

Cloudflare is DNS-only. The owner confirms a public IP and router port-forwarding
control; actual external reachability remains an acceptance check. Automated DDNS
updates the existing A record only after verifying its ID, name and type. Use a
zone-scoped DNS edit token in a private file and install the supplied timer. Do not
publish IPv6 until the corresponding forwarding/filtering is verified.

Use deploy/nginx-bootstrap.conf to obtain the first Let's Encrypt certificate and
then replace it with deploy/nginx-axocare.conf. Forward 80 for the ACME challenge
and redirect, and 443 for HTTPS. Backends remain 127.0.0.1:8080/8081. No public
internal-health, administration, ingestion or camera-device routes are configured.
See [operations](operations.md) for provisioning and renewal.

## Public limits and isolation

- Allow anonymous current/history/incident reads; keep query spans and results
  bounded. Current values distinguish last attempts, last-valid readings and age.
- Rate-limit reads and history separately in nginx; camera admission and media have
  their own application limits and global concurrency bound.
- Overwrite X-Real-IP at the loopback reverse proxy; arbitrary X-Forwarded-For is
  ignored/removed. Never derive quotas from caller-controlled headers on an
  untrusted direct connection.
- Require same-origin camera mutations and an unguessable private capability
  cookie for live media. See [camera sessions](camera.md).
- Serve an embedded, self-contained dashboard and pinned local HLS player. CSP
  excludes third-party scripts, framing, plugins and arbitrary connection origins.
- Never expose Pushover/Cloudflare/device secrets, raw internal exceptions,
  configuration writes or private health fields through the dashboard.

## Failure behavior

When the home link or Pi fails, the public dashboard/history may be inaccessible.
AWS is on standby, so no independent disconnection notification exists. Local
Pushover alerts require both a functioning Pi and internet connectivity. DDNS,
TLS and public-edge failure need not stop local acquisition; verify this explicitly.

No VPS proxy or Cloudflare Tunnel is required. Ordinary public Cloudflare proxy/
Tunnel plans are not assumed to allow public camera video; DNS-only traffic goes
directly to the Pi. See [Cloudflare video guidance](https://developers.cloudflare.com/fundamentals/reference/policies-compliances/delivering-videos-with-cloudflare/).
