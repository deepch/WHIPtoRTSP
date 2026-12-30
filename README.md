**English** · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · [Español](README.es.md) · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# WHIPtoRTSP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Guide](doc/guide.md) · [API](doc/api.md) · [Configuration](config.json) · [Compose](doc/compose.yaml) · [Source build](go.mod)

**Media path** · WHIP → RTSP · H.264 · Opus / G.711

Publish from a browser or OBS. Open the RTSP address in VLC or a recorder.

Publish from OBS, a browser or any WHIP client over WebRTC, and read the
stream as RTSP with ffmpeg, VLC or an NVR. One small Go binary, no ffmpeg,
no GStreamer, no transcoding: H.264 and Opus/G.711 go out as they came in.

> The other direction, RTSP cameras in a browser, is
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC).

<p align="center">
  <img src="doc/img/desktop-stream.jpg" alt="Stream page in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-stream.jpg" alt="Stream page on a phone" width="22%">
</p>

- **WHIP in.** `POST /whip/<name>` with an SDP offer, `201` with the
  answer, `DELETE` to stop (RFC 9725). OBS 30+, browsers, gstreamer
  `whipclientsink`, ffmpeg 8. Optional Bearer token.
- **RTSP out.** `rtsp://host:5541/<name>`. A new viewer starts at the last
  key frame, so the picture comes at once.
- **Go live from the browser.** The web UI publishes your camera and
  microphone over WHIP, no OBS needed.
- **H.264** video, **Opus, PCMA or PCMU** audio, passed through as is.
  Key frames are requested every 2 s, resolution changes are followed.
- **Small.** One static binary with the UI inside, no cgo, no ffmpeg.

| Guide | Architecture | API |
|---|---|---|
| [install, OBS, network recipes, troubleshooting](doc/guide.md) | [diagrams of the data flow, lifecycle and timeouts](doc/architecture.md) | [WHIP and status endpoints with examples](doc/api.md) |

## Quick start

Requires Go 1.26 or newer.

```bash
git clone https://github.com/deepch/WHIPtoRTSP
cd WHIPtoRTSP
go run .
```

1. OBS → **Settings → Stream** → Service **WHIP**, Server
   `http://127.0.0.1:8083/whip/live`. Start Streaming.
   Or open <http://127.0.0.1:8083/publish/live> and press **Go live**.
2. Watch:

```bash
ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/live
```

The web UI is embedded into the binary, so a built binary runs from any
directory:

```bash
CGO_ENABLED=0 go build -o whiptortsp .
./whiptortsp -config /etc/whiptortsp.json
```

Docker:

```bash
docker build -t whiptortsp .
docker run --network host -v $PWD/config.json:/app/config.json whiptortsp
```

WebRTC media goes over UDP ports picked at runtime, so with Docker use
`--network host`, or put every publisher on one port with `webrtc_port`,
publish it (`-p 8189:8189/udp -p 8083:8083 -p 5541:5541`) and put the
host's IP into `ice_candidates`.

<p align="center">
  <img src="doc/img/desktop-publish.jpg" alt="Publishing a camera from the browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-publish.jpg" alt="Publish page on a phone" width="22%">
</p>

## How it works

```mermaid
flowchart LR
    obs["OBS"] -- "WHIP<br/>(WebRTC)" --> whip["vdk format/whip<br/>one Session per publisher"]
    br["browser"] -- "WHIP" --> whip
    whip --> hub[("hub<br/>GOP cache per stream")]
    hub --> r1["RTSP viewer"] -- "RTP over TCP" --> v1["ffmpeg"]
    hub --> r2["RTSP viewer"] -- "RTP over TCP" --> v2["VLC, NVR"]
```

1. The publisher POSTs its SDP offer to `/whip/<name>`. The server answers
   with every ICE candidate in the SDP (no trickle ICE) and a `Location`
   for the session.
2. ICE and DTLS come up, RTP arrives. The session reorders packets (NACK
   retransmits are used), rebuilds whole frames and waits for SPS and PPS;
   then the stream appears under its name.
3. Every RTSP viewer reads from the stream's queue, starting at the last
   key frame, and gets RTP over its RTSP connection. Nothing is decoded.
4. `DELETE` on the `Location`, or a failed connection, removes the stream
   and disconnects its viewers. A new publisher on the same name replaces
   the old one.

[doc/architecture.md](doc/architecture.md) has the sequence, lifecycle and
network diagrams.

The code is a few small packages:

| Package | Job |
|---|---|
| vdk `format/whip` | WHIP endpoint, WebRTC session, RTP → `av.Packet` |
| `internal/hub` | streams by name, one `pubsub.Queue` each |
| `internal/rtspserver` | RTSP server: DESCRIBE, SETUP, PLAY, RTP over TCP |
| `internal/server` | web pages, JSON API, mounts WHIP |
| `internal/config` | `config.json`: parse, defaults, validation |

`main.go` wires them together and handles flags and shutdown.

## Configuration

```json
{
  "server": {
    "http_port": ":8083",
    "rtsp_port": ":5541",
    "token": "",
    "rtsp_user": "",
    "rtsp_password": "",
    "ice_servers": [],
    "ice_username": "",
    "ice_credential": "",
    "ice_candidates": [],
    "webrtc_port": 0,
    "webrtc_port_min": 0,
    "webrtc_port_max": 0
  }
}
```

| Key | Meaning |
|---|---|
| `http_port` | WHIP (`/whip/<name>`) and the web UI, `:8083` or `127.0.0.1:8083` |
| `rtsp_port` | RTSP (`rtsp://host:port/<name>`), default `:5541` |
| `token` | publishers must send `Authorization: Bearer <token>` (OBS: Bearer Token; the publish page asks for it) |
| `rtsp_user`, `rtsp_password` | Basic auth for RTSP viewers, both or none |
| `ice_servers` | extra STUN/TURN URLs. `stun:stun.l.google.com:19302` is always used unless `no_default_stun`. They go to the browser publisher too |
| `ice_username`, `ice_credential` | TURN credentials |
| `no_default_stun` | leave the Google STUN server out (LAN only) |
| `ice_candidates` | public IPs to announce (Docker bridge, cloud VM, 1:1 NAT) |
| `webrtc_port` | one UDP port for every publisher; the one port to forward on a router or publish from Docker |
| `webrtc_port_min`, `webrtc_port_max` | UDP port range for media, both or none |

Unknown keys are reported at start-up. Without a config file the server
starts with flags: `-listen :8083 -rtsp :5541 -token secret`.
`-config path` selects the file.

## HTTP API

| Request | Answer |
|---|---|
| `POST /whip/{name}`, `Content-Type: application/sdp` | `201`, SDP answer, `Location: /whip/{name}/{id}` |
| `DELETE /whip/{name}/{id}` | `200`, the stream ends |
| `GET /api/streams` | live streams: codecs, publisher, viewers, bytes |
| `GET /api/stream/{name}` | one stream, `404` when it is not live |
| `GET /` | the first live stream's page, or how to start |
| `GET /stream/{name}` | stream page with the RTSP URL and commands |
| `GET /publish/{name}` | publish the browser's camera |

Details, error codes and curl examples: [doc/api.md](doc/api.md).

## Limitations

- **Codecs.** Video: H.264 only (VP8, VP9, AV1 offers are rejected with
  400; OBS and browsers send H.264 when it is the only choice). Audio:
  Opus, PCMA, PCMU. Encode without B-frames: WebRTC does not carry them.
- **RTSP transport.** RTP goes over the RTSP TCP connection. A client
  that asks for UDP gets `461 Unsupported Transport` and retries over TCP,
  as ffmpeg does; for VLC use `--rtsp-tcp` if it does not switch.
- **Network.** WebRTC needs a UDP path from the publisher to the server.
  Over the internet, behind NAT or in Docker you need `webrtc_port`
  forwarded plus the public IP in `ice_candidates`, or TURN.
- **No trickle ICE.** The answer carries all candidates; `PATCH` gets 405.
- **Browser publishing** needs `https://` or `localhost` (camera access is
  limited to secure pages).

## Development

```bash
go test -race ./...
```

The end-to-end test runs a real pion WebRTC publisher against the server
and reads the stream back with the vdk RTSP client. After changing classes
in `web/`, rebuild the CSS with the standalone
[Tailwind CLI](https://github.com/tailwindlabs/tailwindcss/releases/tag/v4.1.17):
`tailwindcss -i tools/tailwind/input.css -o web/static/css/app.css --minify`.

## License

MIT. Author: [deepch](https://github.com/deepch).

## Local setup · Go 1.26.0+

Use a test source you control. Keep credentials outside the checkout. Run one server at a time. Use the browser publisher or OBS to send H.264.

```sh
git clone https://github.com/deepch/WHIPtoRTSP.git
cd WHIPtoRTSP
go run . -config config.json
```

### Local sample · [config.json](config.json)

```json
{
  "server": {
    "http_port": ":8083",
    "rtsp_port": ":5541",
    "token": "",
    "ice_servers": [],
    "ice_candidates": [],
    "webrtc_port": 0
  }
}
```

Open the page below. Check the first keyframe, codec support and firewall rules if the player stays blank.

<http://127.0.0.1:8083/publish/demo> · [API](doc/api.md) `POST /whip/demo`

Use H.264 with a short keyframe interval. For WebRTC, check ICE connectivity even when HTTP works.

`ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/demo`

### Docker Compose · Linux

Build the image locally. The Compose example uses host networking on Linux. Use a private network.

```sh
docker compose -f doc/compose.yaml up --build
```

In a container, loopback points to the container. For a source on the host, use a reachable address in a private copy of the configuration.

For bridge networking, set the following fields under server and advertise a reachable host address in ice_candidates. `webrtc_port=8443`.

```sh
docker build -t whiptortsp:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 5541:5541 -v "$PWD/config.json:/app/config.json:ro" whiptortsp:local
```

### Verify the checkout

```sh
go test -short ./...
python3 .github/check_docs.py
```

Related projects · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
