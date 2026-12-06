# Guide

## How it works

```
publisher ──POST /whip/live (SDP offer)──► whip.Server ──201 + answer + Location
          ◄═══════ ICE + DTLS + SRTP (UDP) ═══════►
                                              │ whip.Session (av.Demuxer)
                                              ▼
                                         hub: pubsub.Queue "live" (last GOP)
                                              │
rtsp://host:5541/live ◄── RTSP server ◄───────┘ one cursor per viewer
```

- The POST path names the stream: `/whip/live` → `rtsp://host:5541/live`.
  Names may contain slashes: `/whip/studio/cam1` → `rtsp://host:5541/studio/cam1`.
- A second publisher on the same name replaces the first.
- When the publisher sends `DELETE` or its connection fails, the stream is
  removed and RTSP viewers are disconnected.
- RTSP viewers get the stream from the last key frame. Packets are not
  decoded or re-encoded.

## OBS

OBS 30 or newer has WHIP output.

1. **Settings → Stream**: Service **WHIP**, Server
   `http://<server>:8083/whip/<name>`, Bearer Token = `token` from
   config.json (leave empty when `token` is empty).
2. **Settings → Output**: video encoder x264 or a hardware H.264 encoder,
   keyframe interval 1–2 s, B-frames 0.
3. Start Streaming. The stream appears on `http://<server>:8083/`.

Other WHIP clients work the same way: a browser with a WHIP library,
`gst-launch-1.0 ... ! whipclientsink signaller::whip-endpoint=http://<server>:8083/whip/live`,
or ffmpeg 8 (`-f whip`).

## Watching

```bash
ffplay -rtsp_transport tcp rtsp://<server>:5541/live
ffmpeg -rtsp_transport tcp -i rtsp://<server>:5541/live -c copy out.mkv
vlc --rtsp-tcp rtsp://<server>:5541/live
```

With `rtsp_user`/`rtsp_password`: `rtsp://user:password@<server>:5541/live`.

## Network

WebRTC media goes from the publisher to the server over UDP.

- **LAN**: nothing to set.
- **Server with a public IP**: nothing to set; open UDP (all ports, or the
  `webrtc_port_min`–`webrtc_port_max` range, or `webrtc_port`).
- **Server behind NAT with forwarded ports**: set `webrtc_port` (for example
  `8189`), forward that UDP port, and put the public IP into
  `ice_candidates`.
- **Docker**: `--network host`, or `webrtc_port` + `-p 8189:8189/udp` +
  `ice_candidates` with the host IP, plus `-p 8083:8083 -p 5541:5541`.
- **Strict networks**: add a TURN server to `ice_servers` with
  `ice_username` and `ice_credential`.

The STUN server `stun:stun.l.google.com:19302` is used by default so the
server learns its public address; `no_default_stun: true` turns it off.

## HTTP API

| Request | Answer |
|---|---|
| `POST /whip/<name>`, `Content-Type: application/sdp`, body = offer | `201`, body = answer, `Location: /whip/<name>/<id>` |
| `DELETE /whip/<name>/<id>` | `200` |
| `PATCH` (trickle ICE) | `405`, not supported |
| `GET /api/streams` | JSON list of live streams |

Errors: `401` bad or missing token, `415` wrong Content-Type, `400` an
offer without H.264 video or Opus/PCMA/PCMU audio.

## Troubleshooting

- **OBS: "Failed to connect"**: check the URL and token; `curl
  http://<server>:8083/api/streams` must answer.
- **POST works, no stream appears**: UDP is blocked between OBS and the
  server. See Network.
- **RTSP 404**: the stream is not published (yet), or the name differs.
- **Picture artefacts after packet loss**: the server asks the publisher
  for a key frame (PLI) and skips frames until it comes.
