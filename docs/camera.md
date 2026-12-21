# USB Camera and On-Demand HLS

Updated: 2026-12-20. Software and fake-capture tests are implemented; physical USB,
encoder, throughput and browser acceptance on the installation remain pending.

## Capture and process isolation

The dedicated Pi 4 Model B reuses the generic USB webcam from V1. V1's Go/FFmpeg/
V4L2 MJPEG service provides integration context, not evidence of native H.264.
Enumerate actual formats with v4l2-ctl and identify a stable /dev/v4l/by-id path.

The separate axocare-camera service invokes FFmpeg directly, without a shell, for
one shared capture. The initial output is 640 x 480, 5 fps, H.264 at 500 kbit/s,
with two-second HLS segments. Default libx264 uses one thread, ultrafast and
zerolatency. The optional h264_v4l2m2m path needs its real encoder device permissions;
copy requires input_format: h264 and physical validation of framing/GOP behavior.

systemd restricts the service to its camera device, separate runtime/state paths,
256 MiB memory and one CPU's capacity at reduced scheduling priority. The sensor
process has no video-device access. Adapt DeviceAllow to the verified stable device
and any selected hardware encoder. A camera fault must not stop acquisition.

## Public viewing contract

Dashboard, session and media routes share the HTTPS origin. Explicit visitor action
creates a random HttpOnly/Secure/SameSite=Strict camera_view capability cookie;
the returned session ID is separate from the secret capability. Mutations require
the configured Origin. Never put capabilities in query strings or logs.

- At most five active viewers; a sixth receives 429.
- Hard expiry is five minutes and cannot be extended by renewal or repeated POST.
- Leases last thirty seconds, renewed every fifteen seconds while viewing; hidden
  tabs stop the session and paused playback stops renewals.
- Last demand retains up to fifteen seconds of idle grace, then capture stops.
- One capture/encoder serves all viewers. Direct delivery still consumes home
  upload separately for each viewer; test all five before public acceptance.
- Sessions are bounded in memory and are invalidated by restart. Admission is
  limited to three/minute per client, renewal to six/minute/session, media to
  ten/second/session and at most ten simultaneous media responses.

Only the loopback nginx proxy may supply X-Real-IP, and it overwrites that header
with the actual client address. Direct untrusted peers cannot set their own client
identity via forwarded headers. Keep the camera listener on loopback.

## Media and traffic limits

Each capture gets a new generation; old generations are rejected and removed.
FFmpeg atomically publishes complete segments, retains a three-segment playlist
plus deletion grace, and the supervisor checks a 32 MiB runtime budget each second.
A segment is at most 1 MiB; playlists are at most 64 KiB. A stalled stream is
unavailable after five seconds; startup gets ten seconds before restart. Public
status never starts capture or presents an old frame as current.

Reserve response bytes transactionally in SQLite before sending either playlist
or segment. The default camera payload budget is 100 GiB per UTC month and survives
restarts. Interrupted responses still consume the reserved amount. Exhaustion
rejects viewing/media and stops capture; measurements and local Pushover continue.
Provider/protocol overhead is additional; this is not a hard ISP billing cap.
No camera recordings or media archives are stored in the measurement database.

The dashboard embeds HLS.js 1.7.5 light under its BSD license, with native HLS where
available. It loads no runtime CDN script. Check Safari/native HLS and an MSE
browser on the final public origin.

## Acceptance

Run unit tests for leases, Origin, viewer limits, stale generations/media,
persistent budgets and process lifetime. On the actual Pi verify USB unplug/replug,
codec support, player startup, five viewers and budget exhaustion; measure CPU,
RAM, temperature, upload and sensor timing. Require no camera-caused acquisition
schedule misses. Revisit the media profile if it fails; do not silently replace
the HLS contract with V1 MJPEG.

Sources: [FFmpeg HLS muxer](https://ffmpeg.org/ffmpeg-formats.html#hls),
[HLS.js](https://github.com/video-dev/hls.js), and the V1 camera_service source.
