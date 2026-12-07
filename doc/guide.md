# Guide

Setup and everyday use. How it works inside: [architecture](architecture.md).
Endpoints: [API](api.md).

- [Install](#install)
- [Publish from OBS](#publish-from-obs)
- [Publish from a browser](#publish-from-a-browser)
- [Other WHIP clients](#other-whip-clients)
- [Watch over RTSP](#watch-over-rtsp)
- [Stream names](#stream-names)
- [Network recipes](#network-recipes)
- [Security](#security)
- [Troubleshooting](#troubleshooting)

## Install

From source (Go 1.25 or newer):

```bash
git clone https://github.com/deepch/WHIPtoRTSP
cd WHIPtoRTSP
CGO_ENABLED=0 go build -o whiptortsp .
./whiptortsp                         # reads ./config.json
./whiptortsp -config /etc/whiptortsp.json
./whiptortsp -listen :8083 -rtsp :5541 -token secret   # no config file
```

Docker:

```bash
docker build -t whiptortsp .
docker run --network host -v $PWD/config.json:/app/config.json whiptortsp
```

Open `http://<server>:8083/`. With nothing live it shows the OBS URL and
the RTSP URL to copy.

## Publish from OBS

OBS 30 or newer has WHIP output.

1. **Settings → Stream**: Service **WHIP**, Server
   `http://<server>:8083/whip/<name>`, Bearer Token = `token` from
   config.json (empty when `token` is empty).
2. **Settings → Output** (Advanced): encoder x264 or a hardware H.264
   encoder, keyframe interval 1–2 s, B-frames 0, rate control CBR.
3. **Start Streaming.** The stream shows up under **Live streams** and on
   `rtsp://<server>:5541/<name>`.

## Publish from a browser

Open `http://<server>:8083/publish/<name>` (or type a name in the header
and press **Go live**). Pick the camera and microphone, press **Go live**;
**Stop** ends the stream.

Browsers give camera access only to secure pages: `localhost` works, any
other host needs `https://`. Put the server behind a reverse proxy with
TLS (Caddy, nginx) for that; WHIP works through it, only the media goes
directly over UDP.

The page asks the browser for H.264 first. The server asks for a key frame
every 2 s (browsers send one only when asked) and follows the resolution
changes browsers make in the first seconds.

## Other WHIP clients

Anything that speaks WHIP with H.264 works the same way: POST to
`http://<server>:8083/whip/<name>` with the Bearer token if set. Known
clients: gstreamer `whipclientsink`, ffmpeg 8 (`-f whip`), WHIP libraries
for the browser. Only OBS-style non-trickle ICE is needed; the server does
not support `PATCH`.

## Watch over RTSP

```bash
ffplay -rtsp_transport tcp rtsp://<server>:5541/live
ffmpeg -rtsp_transport tcp -i rtsp://<server>:5541/live -c copy live.mkv
vlc --rtsp-tcp rtsp://<server>:5541/live
```

The stream page lists the same commands with copy buttons. With
`rtsp_user`/`rtsp_password`: `rtsp://user:password@<server>:5541/live`.

RTP goes over the RTSP TCP connection. ffmpeg asks for UDP first, gets
`461` and switches by itself; `-rtsp_transport tcp` skips that step.

## Stream names

- The POST path names the stream: `/whip/live` → `rtsp://host:5541/live`.
  Names may contain slashes: `/whip/studio/cam1` → `rtsp://host:5541/studio/cam1`.
- A second publisher on the same name replaces the first.
- When the publisher sends `DELETE` or its connection fails, the stream is
  removed and its RTSP viewers are disconnected; they reconnect when the
  next publisher is live.

## Network recipes

WebRTC media goes from the publisher to the server over UDP. RTSP viewers
use plain TCP.

| Where the server is | What to set |
|---|---|
| Same LAN as the publisher | nothing |
| Public IP (VPS) | open UDP: all ports, or `webrtc_port_min`–`webrtc_port_max`, or one `webrtc_port` |
| Behind NAT, ports forwarded | `webrtc_port: 8189`, forward UDP 8189, public IP in `ice_candidates` |
| Docker, host network | `--network host`, nothing else |
| Docker, bridge network | `webrtc_port: 8189`, `-p 8189:8189/udp -p 8083:8083 -p 5541:5541`, host IP in `ice_candidates` |
| Publisher on a strict network | a TURN server in `ice_servers` with `ice_username` and `ice_credential` |

`stun:stun.l.google.com:19302` is used by default so the server learns
its public address; `no_default_stun: true` turns it off for LAN-only
setups.

Example for a VPS with one port:

```json
{
  "server": {
    "http_port": ":8083",
    "rtsp_port": ":5541",
    "token": "change-me",
    "webrtc_port": 8189,
    "ice_candidates": ["203.0.113.10"]
  }
}
```

## Security

- Set `token` when the HTTP port is reachable from the internet; without
  it anyone can publish.
- Set `rtsp_user`/`rtsp_password`, or bind RTSP to a private address
  (`"rtsp_port": "10.0.0.5:5541"`), to keep viewers in.
- WHIP sends the token in a header; use `https://` (a reverse proxy) when
  it crosses the internet.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| OBS: "Failed to connect" | wrong URL or token; `curl http://<server>:8083/api/streams` must answer |
| POST works, the stream never appears | no UDP path between publisher and server; see [Network recipes](#network-recipes). The log shows `peer did not connect in time` after 30 s |
| `no supported track` (400) | the client offers only VP8/VP9/AV1; switch it to H.264 |
| Publish page: "No camera access" | open it on `https://` or `localhost` |
| RTSP `404` | the stream is not live (yet), or the name differs; see `/api/streams` |
| Picture freezes for a moment after packet loss | the server asked for a key frame (PLI) and skips frames until it comes |
| VLC shows nothing | use `--rtsp-tcp` |
