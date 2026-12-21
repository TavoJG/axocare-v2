# Axocare V2 Design

Updated: 2026-12-20. Software implemented on the development host; physical
commissioning and public deployment remain pending.

## Outcome and scope

Monitor one axolotl aquarium with a dedicated Raspberry Pi 4 Model B and the same
USB webcam used in V1. Reuse the DS18B20 water sensor and AHT20/BMP280 ambient
module. Shelly EM Mini Gen4 acquisition is deferred during deployment. Acquisition,
history, the dashboard and local alerts run on the Pi. The separate household DNS/Tailscale subnet router is outside this host.

The chiller is a Peltier unit with its own thermostat: start cooling at 19.0 C and
stop at 18.5 C. Axocare never controls it. When enabled later, Shelly measures the chiller AC feed,
excluding separately powered equipment. Electrical activity cannot prove water
circulation or cooling effectiveness. Keep inferred activity unknown until real
cycles establish a baseline. Calibration is deferred with zero correction.

## Selected architecture

```mermaid
flowchart LR
    Sensors[Water and ambient sensors] --> Pi[Pi acquisition and SQLite]
    Pi --> Alerts[Local alert evaluator and durable delivery queue]
    Alerts --> Pushover[Pushover]
    Browser[Public browser] --> Edge[DDNS and nginx HTTPS on Pi]
    Edge --> Dashboard[Embedded dashboard and bounded read API]
    Dashboard --> Pi
    Edge --> Camera[Separate on-demand USB HLS service]
```

The owner confirms a public IP and router forwarding control. Use Cloudflare
DNS-only at `axocare.example.com`, automated DDNS, nginx, and Let's Encrypt. Expose
approved public reads and bounded anonymous camera sessions; keep administration,
internal health, sensors, and credentials private. See [public access](public-access.md).

AWS is the future external monitor and is explicitly **on standby**. Do not
implement or provision it in this phase. The [AWS TODO](external-monitoring.md#todo-resume-aws-external-monitoring)
retains the future receiver, durable ACK, incident ownership and outage-detection
work. No dedicated Axocare VPS is required. A Pi or home internet failure makes the
dashboard unavailable and currently has no independent disconnection notification.

## Local responsibilities

The current installation sets shelly_enabled: false. Do not poll a placeholder
address or generate missing-Shelly alerts; power fields are unavailable, excluded
from overall freshness and hidden in the dashboard. The implemented adapter and
prior history remain available for a later explicitly enabled installation.

- One Go process acquires sensors every ten seconds and Shelly power every five
  seconds, can read cumulative energy every minute when Shelly is enabled, persists SQLite, serves the
  dashboard/API, and runs independent evaluation/delivery workers.
- Acquisition never waits for Pushover or camera operations. Water and ambient
  failures remain independent. Failed attempts and last-valid values are distinct.
- The selected deployment explicitly disables remote uploads. No receiver URL or
  device token is required and no new remote records are queued. Existing queued
  data is preserved under local-only maintenance without synthetic ACKs; it counts
  toward storage and needs explicit migration before future reactivation.
- Store thirty days of detail and one year of minute summaries. Averages roll up
  sums/counts; energy deltas preserve gaps and reset epochs. Queries are bounded
  to 2,000 points. See [the data model](data-model.md).
- The Pi owns temperature/sensor incident decisions, SQLite notification intents,
  provider retries, 20-minute reminders, and recovery. Pushover secrets remain in
  a private local file; browser assets and incident reads contain no credentials.
- Run camera capture and HLS delivery in a separate systemd service/account with
  restricted video-device access and CPU/memory limits. See [camera](camera.md).

## Water-temperature alert thresholds

High temperature: strictly above 20.5 C for sixty seconds, recovering at or below
20.0 C for sixty seconds. Low temperature: strictly below 14.0 C for five minutes,
recovering at or above 14.5 C for sixty seconds. High incidents use Pushover priority
1; other incidents and recovery use priority 0. Preserve the rules in [alerts](alerts.md).

Use monotonic process uptime for continuity; gaps, invalid data, boot changes or
uncertain clock reset pending/recovery timers. A firing incident stays open through
uncertainty. Stored old readings do not prove current recovery or trigger past
excursions. Independent installation-silence detection is an AWS TODO.

## Hardware and delivery gates

Proposed baseline is Raspberry Pi OS Lite 64-bit with Linux ARM64/CGO SQLite.
Pin and verify the real image, compiler, sysroot and artifact checksums; successful
cross-compilation alone is not production acceptance. RAM, storage, UPS coverage,
USB formats and home upload remain measurements, not verified hardware claims.

V1 provides a Go/FFmpeg/V4L2 MJPEG integration reference with defaults of 640 x 480
at 15 fps. The selected V2 public path is H.264/HLS at an initial 640 x 480 and 5 fps.
Validate a compatible encoder on the actual Pi; MJPEG capture is not proof of native
H.264 support. Keep one capture shared by up to five finite viewing sessions.

Build assets off-device. Back up authoritative Pi history weekly from the owner's
development server, retaining four verified successful copies. Camera media is
transient and is not archived. See [backups](backups.md) and [acceptance](implementation-plan.md).

AI, previous-history import, relay actuation and automatic thermostat control remain
out of scope. Production release requires the hardware, outage/restart, real
notification, TLS-renewal and restore checks in [operations](operations.md).
