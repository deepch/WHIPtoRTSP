# API

The HTTP port (`http_port`, default `:8083`) serves WHIP, a small JSON
API and the web pages. The RTSP port (`rtsp_port`, default `:5541`) serves
the streams.

## WHIP

WHIP is [RFC 9725](https://www.rfc-editor.org/rfc/rfc9725). The URL path
after `/whip/` is the stream name; names may contain slashes
(`/whip/studio/cam1` → `rtsp://host:5541/studio/cam1`).

### Publish

```
POST /whip/{name}
Content-Type: application/sdp
Authorization: Bearer <token>      (only when token is set)

<SDP offer>
```

| Status | Meaning |
|---|---|
| `201 Created` | body: SDP answer with every ICE candidate; `Location: /whip/{name}/{id}` |
| `400` | not an SDP offer, or no H.264 video and no Opus/PCMA/PCMU audio in it |
| `401` | token missing or wrong (`WWW-Authenticate: Bearer`) |
| `413` | offer over 64 KB |
| `415` | `Content-Type` is not `application/sdp` |

### Stop

```
DELETE /whip/{name}/{id}
Authorization: Bearer <token>
```

`200`, or `404` when the session is gone. The stream disappears and its
RTSP viewers are disconnected.

### Not supported

`PATCH` (trickle ICE, ICE restart) answers `405`. `OPTIONS` answers `204`
with CORS headers, so a page on another origin can publish.

## JSON

### `GET /api/streams`

```json
{
  "rtsp_port": "5541",
  "streams": [
    {
      "name": "live",
      "video": "H264 1280x720",
      "audio": "OPUS 48000 Hz",
      "started": "2026-12-07T07:28:46+03:00",
      "publisher": "192.168.1.20:61884",
      "user_agent": "Mozilla/5.0 ... Chrome/131.0.0.0 Safari/537.36",
      "viewers": 1,
      "packets": 2776,
      "bytes": 1297352
    }
  ]
}
```

`bytes` counts payload since the stream started; the stream page turns
two readings into a bitrate.

### `GET /api/stream/{name}`

One element of the list above, or `404 {"error":"stream is not live"}`.

## Pages

| Path | Page |
|---|---|
| `/` | redirect to the first live stream, or how to start publishing |
| `/stream/{name}` | status, RTSP URL and ready-made ffplay / ffmpeg / VLC commands; waits for the stream when it is not live |
| `/publish/{name}` | publish the browser's camera and microphone over WHIP (needs `https://` or `localhost`) |
| `/publish?name=x` | the header form; redirects to `/publish/x` |

The publish page is plain JavaScript in
[`web/static/js/app.js`](../web/static/js/app.js): `getUserMedia`, one
send-only transceiver per track, H.264 first via `setCodecPreferences`,
`POST` the offer, set the answer, `DELETE` on Stop.

## RTSP

```
rtsp://[user:password@]host:5541/{name}
```

| Method | Answer |
|---|---|
| `OPTIONS` | `200`, no auth needed |
| `DESCRIBE` | SDP: `H264/90000` with `sprop-parameter-sets`, `opus/48000/2`, `PCMA/8000` or `PCMU/8000`; `404` when the stream is not live |
| `SETUP` | `RTP/AVP/TCP;interleaved=a-b` → `200`; UDP → `461` |
| `PLAY` | `200`, then RTP interleaved on the same connection |
| `GET_PARAMETER` | `200` (keep-alive) |
| `TEARDOWN` | `200`, connection closed |

With `rtsp_user`/`rtsp_password` set, every method except `OPTIONS` needs
Basic auth; a request without it gets `401`.

```bash
ffprobe -rtsp_transport tcp rtsp://127.0.0.1:5541/live
ffmpeg -rtsp_transport tcp -i rtsp://127.0.0.1:5541/live -c copy live.mkv
```
