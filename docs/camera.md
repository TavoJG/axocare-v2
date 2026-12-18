# Camera Design

Status: Public on-demand viewing requirements approved; H.264-to-HLS transport
and operating defaults specified for phased implementation with hardware gates.

## Confirmed hardware and scope

The owner identified a 5 MP OV5647 camera module marketed for Raspberry Pi Zero,
Zero W, and Zero 2 W. The acquisition host remains the original Pi Zero W 1.1,
not the Zero 2 W. Camera viewing is included; AI and old measurement-history import
are excluded. The owner selected public video on demand without sign-in. This
does not imply video recording or image archival.

The OV5647 is supported by Raspberry Pi's camera software. The Zero family uses
a 22-pin mini CSI connector. Verify the purchased board and supplied cable: a
camera board with the standard 15-pin connector needs a suitable 15-to-22-pin
camera cable, while some Zero-specific modules have different board connectors.
The seller's title alone does not confirm the actual cable supplied.

Use the supported Raspberry Pi camera stack available on the selected OS, with
`libcamera` and `rpicam-apps` as the candidate capture path. Confirm sensor detection
and ARMv6 package availability on the actual OS image. Do not reuse the old USB
camera's FFmpeg `/dev/video0` assumptions for this CSI sensor.

## Selected viewing behavior

The dashboard presents a public "View camera" action. Opening the dashboard alone
must not start video. A visitor explicitly requests a bounded viewing session;
the first valid active session triggers capture, and additional viewers share
the same upstream feed. Periodic still-image viewing was considered but was not
selected as the primary camera experience.

Approved viewing targets, subject to hardware acceptance:

- Capture at 640 x 480 and 5 fps.
- Cap public viewing at five concurrent sessions and five minutes per session.
  A visitor can request a new session, subject to start-rate and global limits.

Engineering defaults to implement and validate:

- Start bitrate evaluation at a 0.5 Mbit/s H.264 target.
- Stop capture after fifteen seconds without an active viewer lease. A short
  renewable lease, rather than browser disconnect events alone, determines
  activity. Expired sessions cannot keep a stream running indefinitely.
- Do not automatically retry or renew viewing forever from a background tab.
- Use per-IP session-start limits and global capture/runtime and bandwidth
  budgets. Public session tokens are short-lived capabilities, not user login.

These dimensions, rates, and limits are targets, not measured performance
guarantees. Use H.264 capture and HLS packaging on the VPS without transcoding.
The camera agent supervises `rpicam-vid`, requests hardware encoding where
available, and uploads one elementary H.264 stream over authenticated HTTPS.
FFmpeg on the VPS remuxes it to MPEG-TS HLS segments. Require inline stream
headers and a two-second keyframe interval so a restarted relay can decode.
Validate baseline-profile browser compatibility and stream-copy timestamp
generation on the original Zero before deployment.

Use two-second target segments, six playlist entries, a 32 MiB live-media limit,
and removal of obsolete segments. Browser playback uses native HLS where supported
or a pinned, locally bundled hls.js player. Budget five to fifteen seconds of
start/playback delay; this is observation video, not a real-time control channel.
If the hardware/codec acceptance gate fails, revisit camera encoding/transport
without changing sensor timing or claiming the video feature already works.

The VPS owns viewer leases and desired camera activity. The camera agent polls
authenticated demand every five seconds, separate from telemetry. Each demand
expires in fifteen seconds unless refreshed. Renew browser leases every fifteen
seconds while visibly playing; leases expire after thirty seconds and never
extend the five-minute hard session expiry. The final viewer explicitly stopping
allows a fifteen-second capture idle grace; an abruptly closed browser can take
up to the thirty-second lease plus that grace to release capture. The endpoint
contract is specified in [OpenAPI](../api/openapi.yaml).
Loss of control connectivity must expire capture demand rather than leaving
unbounded camera work running. Tailscale pull/relay remains an alternative, not a
second simultaneous control path.

Use an independent Go camera agent and capture child. It shares only the device
identity/credential and configuration, not the acquisition database connection.
Do not pass arbitrary caller input as subprocess arguments. The VPS assigns a
capture generation UUID; permit one upload for that generation, terminate on
demand expiry, and discard stale generations. Streaming requests are limited to
ten minutes or 100 MiB and five seconds without input. Rotate a long-running
upload only while demand remains valid, with a new generation and a visible
startup/discontinuity rather than silently replaying old segments.

All anonymous viewing uses a short-lived HttpOnly/Secure/SameSite capability cookie
scoped to camera paths. Validate same-origin session creation, not a user login.
Browser media requests require a valid current lease and hard expiry. Keep sessions
in bounded VPS memory and invalidate them on restart. Do not expose capability
tokens in query strings, playlist URLs, logs, or public status.

Run capture with independent supervision so a camera error or restart cannot stop
temperature acquisition. Bound capture memory, pending frames, upload timeouts,
and concurrency. A camera failure should leave the dashboard measurements usable
and show the last image's actual capture time and stale status.

Relay public content through the VPS without exposing the Pi directly. One shared
capture/upload path must serve multiple visitors; do not create a Pi camera
capture or home uplink stream per public viewer. Do not retain camera media in
SQLite or the measurement history by default. Latest-image replacement and any
temporary media files require explicit byte and age limits.

## Public delivery and Cloudflare

Do not assume ordinary Cloudflare proxy service can deliver camera video. Its
published guidance directs video delivery to appropriate paid services or a
DNS-only hostname. The owner selected direct DNS-only HTTPS hosting for dashboard
and video at `axocare.example.com`, with separate media-route limits.
`video.axocare.example.com` is optional if a separate media hostname is useful later.
No DNS mode or additional hostname has been deployed.

Use the same origin for dashboard, session operations, playlist, and live segments.
No CORS relaxation or second hostname is required in the selected deployment.

Direct video access means the VPS IP is public and nginx must protect media
without depending on Cloudflare's edge rules. Derive the client IP from the
actual connection and keep default/unknown hosts closed. If dashboard-only
Cloudflare proxying is chosen later, separate its trusted-source policy from the
direct media policy; do not apply Cloudflare-only filtering to the video path.

Expose only current live media for unexpired viewing sessions. Configure the
necessary cross-origin media policy for the selected player, restrict permitted
methods, bound concurrent connections, and ensure media request limits account
for playlists and segments. Dashboard API rate limits are not suitable unchanged
for video. Deletion of expired media and correct no-archive behavior require
acceptance checks.

At a constant 0.5 Mbit/s payload, five minutes is approximately 18.75 MB per viewer
before protocol overhead. Thirty minutes per day for one viewer is approximately
3.38 GB per 30-day month. Aggregate traffic scales with viewer time, not just the
number of Pi capture sessions. A session limit alone does not bound monthly usage;
specify an aggregate budget and a camera-only shutoff policy before public launch.

The implementation default is 100 GiB of camera response payload per UTC month,
separate from dashboard/ingestion traffic and the provider's transfer accounting.
Conservatively reserve each segment's response bytes in persistent usage state
before sending it; interrupted transfers still consume that budget. At exhaustion,
deny new/renewed viewing and show camera budget exhaustion while acquisition,
public measurements, and Pushover continue. Reset at the next UTC month or by
explicit private operator action. This is an application budget, not a provider
billing cap; protocol overhead and non-camera traffic are additional.

Limit new sessions to three/minute per IP with burst three, lease renewals to
six/minute per session, and media requests to ten/second per capability with burst
ten. Permit at most ten simultaneous media responses globally. These limits are
separate from public measurement quotas and require multi-viewer acceptance tests.
Keep the maximum of five viewers and five-minute hard expiry unchanged.

## Hardware and deployment verification

- Measure bitrate/load, the 100 GiB monthly counter, idle termination, and live
  media limits. These engineering defaults are specified above.
- OS image and package support on the original Pi Zero W.
- Cable/connector verification and camera placement.
- Camera recording, if requested later, as a separate retention and cost decision.
- Validate OpenAPI session/demand/stream behavior, player support and observed
  startup delay. Mark media unavailable if no upstream bytes arrive for five
  seconds; never present a retained old frame as current video.
- DNS-only same-origin hosting is selected. Camera traffic is additional to the
  previous light-dashboard estimate.

## Acceptance criteria to specify before implementation

Verify camera detection, stable capture, reconnect behavior, stale-media handling,
and multi-viewer sharing on the actual board. Measure CPU, RAM, Wi-Fi throughput,
and local sensor timing during capture and public-view load. Camera work must not
delay or block the approved measurement and synchronization schedules. Adjust
camera quality before accepting interference with monitoring.

## Sources

- [Raspberry Pi camera hardware](https://www.raspberrypi.com/documentation/accessories/camera.html).
- [Raspberry Pi camera software and OV5647 support](https://www.raspberrypi.com/documentation/accessories/camera-software.html).
- [Cloudflare guidance on video delivery](https://developers.cloudflare.com/fundamentals/reference/policies-compliances/delivering-videos-with-cloudflare/).
- [FFmpeg HLS muxer](https://ffmpeg.org/ffmpeg-formats.html#hls).
- [hls.js player and browser compatibility](https://github.com/video-dev/hls.js).
