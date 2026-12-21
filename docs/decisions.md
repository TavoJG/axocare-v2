# Design Decision Register

Updated: 2026-12-20. Software adaptation implemented; no physical deployment has
been performed. Hardware and public-access acceptance remain pending.

## Current approved decisions

| Area | Decision |
| --- | --- |
| Purpose | Monitor one axolotl aquarium and its Peltier chiller; no actuation |
| Hardware | Dedicated Pi 4 Model B and the V1 USB webcam; separate household DNS/router infrastructure |
| Sensors | DS18B20 water and AHT20/BMP280 ambient every 10 seconds |
| Shelly | Explicitly deferred by owner during deployment; no acquisition or missing-Shelly alerts in the current phase |
| Local application | Go acquisition, SQLite, dashboard/read API, alert evaluator and asynchronous delivery |
| OS/build | Proposed Lite 64-bit, ARM64 with CGO; pin actual image/compiler/sysroot during commissioning |
| Public access | DDNS and direct HTTPS at axocare.example.com; Cloudflare DNS-only; public read-only dashboard |
| Remote synchronization | Explicitly disabled in the selected example; no new remote backlog; preserve existing queued records |
| Alerts | Pi evaluates temperature and sensor rules; Pushover with durable incident/outbox state |
| High temperature | > 20.5 C for 60 seconds; <= 20.0 C for 60 seconds to recover; priority 1 |
| Low temperature | < 14.0 C for 300 seconds; >= 14.5 C for 60 seconds to recover; priority 0 |
| Notifications | 20-minute reminders from provider acceptance; normal-priority recovery; uncertain retries may duplicate |
| History | 30 days of detail and one year of minute summaries, all on the Pi |
| Camera | Separate USB H.264/HLS service; initial 640 x 480 at 5 fps, five viewers, five-minute hard expiry |
| Camera budgets | Thirty-second renewable leases, bounded media, persistent 100 GiB/month payload limit; no archive |
| Backup | Development server fetches weekly consistent Pi snapshots privately; retain four successful copies |
| Outage availability | Public history may disappear during a Pi/home internet outage |
| AWS | Future independent monitor selected, explicitly deferred; documentation TODO only |
| Visibility limitation | Pi/internet failure has no independent notification until external monitoring is enabled |
| Thermostat | Independent Peltier thermostat starts at 19.0 C and stops at 18.5 C |
| Calibration | Deferred; zero correction and uncalibrated-v1 |
| Exclusions | AI, importing old history, relays, thermostat actuation and video archiving |

## Deferred Shelly acquisition

The owner excluded Shelly from the current installation. Set shelly_enabled: false
explicitly; no Shelly URL is required, no power worker runs, missing-Shelly alerts
are suppressed and the dashboard hides the power card. Old power history and
incidents remain stored; disabling acquisition is not evidence of recovery.
Re-enable only after the device and its address are commissioned.

## Deferred AWS work

Keep the [AWS TODO](external-monitoring.md#todo-resume-aws-external-monitoring).
Resumption requires its durable monitoring-acceptance contract, replay/deduplication
horizon, independent silence evaluation and coordinated transfer of alert ownership
so the Pi and AWS do not send duplicate alerts. Historical browsing need not move
back to a remote database.

## Superseded baseline

The Pi Zero W/ARMv6, OV5647 CSI capture and DigitalOcean-hosted dashboard/evaluator
were replaced by the dedicated Pi 4/USB/DDNS design. Legacy uploader support and
its tested receiver contract remain for explicit future use; remote endpoints are
not served by the current Pi application. Existing configurations without the new
upload_enabled flag retain their legacy enabled default; use the updated example
with an explicit false value for the selected deployment.

## Commissioning record

Record actual RAM, storage, image/toolchain hashes, camera USB ID and formats,
encoder support, GPIO/I2C addresses, Shelly firmware/payloads, UPS coverage/runtime,
upload capacity, certificate renewal, external reachability, Pushover delivery,
24-hour soak and isolated backup restoration. These remain unverified until run
on the actual installation. Chiller-state inference stays disabled until calibrated
against real operating cycles.
