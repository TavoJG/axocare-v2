# Design Decision Register

Updated: 2026-12-18.

Status: V1 design specified for phased implementation. Requirements are approved;
engineering defaults are documented. Physical commissioning is not yet complete.

## Approved decisions

| Area | Decision |
| --- | --- |
| Purpose | Observe one aquarium and its Peltier chiller; no actuation |
| Local hardware | Pi Zero W 1.1, DS18B20 in the water, AHT20/BMP280 for ambient readings |
| Local storage and OS | 128 GB microSD and Raspberry Pi OS Lite 32-bit; exact Zero W-compatible image to verify |
| Local application | One Go process for acquisition, SQLite, local read API, and synchronization |
| Shelly | Local HTTP polling every 5 seconds; dedicated to chiller AC consumption |
| Sensors | Water and ambient measurements every 10 seconds |
| Remote reporting | Authenticated HTTPS/JSON batches every 30 seconds with intermediate samples; no gRPC |
| Chiller thermostat | Independent thermostat starts at 19.0 C and stops at 18.5 C |
| High temperature | Above 20.5 C for 60 seconds; recovery at or below 20.0 C |
| Low temperature | Below 14.0 C for 5 minutes; recovery at or above 14.5 C |
| Notifications | Pushover high priority and 20-minute reminders for high temperature; normal priority for other incidents and recovery notifications |
| Outage timing | Installation reports missing for 3 minutes; water/Shelly invalid or missing for 60 seconds; ambient unavailable for 5 minutes |
| Temperature recovery continuity | Require 60 seconds of consecutive valid readings on the recovery side of the boundary |
| Remote hosting | DigitalOcean VPS; Go monitoring service and remote SQLite |
| Database backup | Weekly development-server cron job; retain four successful copies; no DigitalOcean automatic backup add-on |
| Public access | Anonymous read-only dashboard with throttling; authenticated ingestion; private administration |
| HTTPS | nginx and Let's Encrypt at `axocare.jigo.dev` |
| DNS | Cloudflare DNS-only; public HTTPS traffic connects directly to the VPS |
| Independent VPS watchdog | Deferred by owner; no Healthchecks.io or other external VPS watchdog in V1 |
| Network | Existing Pi 4 provides DNS and Tailscale subnet routing; use Tailscale for VPS administration and optional diagnostics |
| Power | UPS support confirmed for the installation; actual device coverage and runtime require commissioning verification |
| History | 30 days of detail and one year of minute summaries remotely |
| Camera | OV5647 5 MP; public on-demand video, 640 x 480 at 5 fps, five-minute sessions, five concurrent viewers |
| AI and old history | No AI features and no import from the previous project |
| Calibration | Deferred; zero correction until separately validated |
| Implementation status | Local Pi service and deployment templates implemented; hardware acceptance and remote services pending |

## Commissioning inputs

| Topic | Why it affects implementation |
| --- | --- |
| Camera connector and cable verification | OV5647 5 MP module identified; verify the actual board/cable against the Pi Zero CSI connector |
| UPS coverage and runtime | UPS confirmed; verify actual connected devices and runtime as a commissioning item |

## Technical defaults and handover

The design package includes the OpenAPI contract, data model, alert matrix,
camera transport, operations/restore runbook, and phased implementation plan.
Routine engineering defaults below can be tuned by measured acceptance results
without changing the owner's requirements. No deployment has been performed.

- VPS: 1 GiB Basic Droplet at USD 6/month before tax. Provider backups are excluded.
  Default NYC3/Ubuntu 24.04 LTS; weekly backup Sunday 03:00 America/Mexico_City,
  four successful copies, four-hour operator-started restore objective.
- Connectivity outage: report after 3 minutes without live reports; evaluate every
  minute. Approved; detect silence even while the home network is unreachable.
- Component freshness: water and Shelly incidents after 60 seconds without valid
  samples while reports continue; ambient warning after 5 minutes. Approved.
- Temperature recovery debounce: 60 seconds of fresh consecutive readings on the
  recovery side of the boundary. Approved.
- Other incident reminders: every 20 minutes, with one opening and recovery notice.
- Maintenance: a time-limited suppression mode that records incidents and resumes
  notification automatically; two-hour maximum, private host-local management.
- Cloudflare DNS-only is selected. Independent VPS watchdog is deferred; do not
  create Healthchecks.io checks. See the documented accepted monitoring gap.
- Local raw history and queue age: 30 days; queue payload cap 2 GiB, application
  DB/journal budget 8 GiB, free-space reserve 2 GiB; explicit loss accounting.
  Replay is bounded to four batches/minute plus live reports.
- Camera workload must not block measurements, persistence, or notifications.
  Independent camera agent supervises rpicam H.264 capture; HTTPS upload feeds a
  VPS FFmpeg stream-copy HLS relay. Initial bitrate 0.5 Mbit/s, idle grace 15 s,
  live-media cap 32 MiB, camera payload budget 100 GiB/month; no video archive.
- nginx/Certbot HTTP-01 handles public TLS; Tailscale handles private administration.
- No independent VPS/backup watchdog in V1. This is an accepted visibility gap,
  not an unfinished deployment dependency.

Hardware commissioning items such as actual sensor addresses, chiller power-state
thresholds, electrical nameplate, and DS18B20 calibration must be tracked without
claiming they were validated during design. Keep dependent chiller diagnosis
disabled until its inputs and baseline are verified.

## Reference documents

- [Architecture](design.md).
- [External monitoring](external-monitoring.md).
- [Public access](public-access.md).
- [Cost comparison](cost-estimate.md).
- [OpenAPI](../api/openapi.yaml).
- [Data model](data-model.md).
- [Alert matrix](alerts.md).
- [Operations](operations.md).
- [Implementation/acceptance plan](implementation-plan.md).
