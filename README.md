**English** · [Русский](README.ru.md)

# WHIPtoRTSP

Publish from OBS (or any WHIP client) over WebRTC, read the stream as RTSP
with ffmpeg, VLC or an NVR. One small Go binary, no ffmpeg, no GStreamer,
no transcoding: H.264 and Opus/G.711 go out as they came in.

```
OBS ── WHIP (WebRTC) ──► WHIPtoRTSP ── RTSP ──► ffmpeg, VLC, NVR
     http://host:8083/whip/live      rtsp://host:5541/live
```

- **WHIP in.** `POST /whip/<name>` with an SDP offer, `201` with the
  answer, `DELETE` to stop. Optional Bearer token.
- **RTSP out.** `rtsp://host:5541/<name>`, RTP over TCP. A new viewer
  starts at the last key frame, so the picture comes at once.
- **H.264** video, **Opus, PCMA or PCMU** audio, passed through as is.
- **Status page** on `http://host:8083/` lists the live streams.
- Built on [vdk](https://github.com/deepch/vdk) `format/whip`.

See [doc/guide.md](doc/guide.md) for OBS, ffmpeg, Docker and NAT setups.

## Quick start

Requires Go 1.25 or newer.

```bash
git clone https://github.com/deepch/WHIPtoRTSP
cd WHIPtoRTSP
go run .
```

1. OBS 30 or newer → **Settings → Stream** → Service **WHIP**,
   Server `http://127.0.0.1:8083/whip/live`. Start streaming.
2. Watch:

```bash
ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/live
```

Build a binary (the status page is embedded):

```bash
CGO_ENABLED=0 go build -o whiptortsp .
./whiptortsp -config /etc/whiptortsp.json
```

Docker:

```bash
docker build -t whiptortsp .
docker run --network host -v $PWD/config.json:/app/config.json whiptortsp
```

## config.json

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

| Key | Default | Meaning |
|---|---|---|
| `http_port` | `:8083` | WHIP (`/whip/<name>`) and the status page |
| `rtsp_port` | `:5541` | RTSP (`rtsp://host:port/<name>`) |
| `token` | empty | publishers must send `Authorization: Bearer <token>` (OBS: Bearer Token) |
| `rtsp_user`, `rtsp_password` | empty | Basic auth for RTSP viewers |
| `ice_servers` | empty | extra STUN/TURN URLs; `stun:stun.l.google.com:19302` is always used unless `no_default_stun` |
| `ice_username`, `ice_credential` | empty | TURN credentials |
| `no_default_stun` | `false` | leave the Google STUN server out (LAN only) |
| `ice_candidates` | empty | public IPs to announce (1:1 NAT, Docker bridge, cloud VM) |
| `webrtc_port` | `0` | put every publisher on this one UDP port |
| `webrtc_port_min`, `webrtc_port_max` | `0` | UDP port range for WebRTC media |

## Limits

- Video is H.264 only. Keep B-frames off in the encoder: WebRTC does not
  carry them.
- RTSP is served over TCP. Clients that ask for UDP get
  `461 Unsupported Transport` and retry over TCP, as ffmpeg does. For VLC
  use `--rtsp-tcp` if it does not switch by itself.
- No trickle ICE: the answer carries all candidates.

## License

MIT
