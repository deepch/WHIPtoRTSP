# Architecture

How WHIPtoRTSP turns one WebRTC publisher per stream into any number of
RTSP viewers, and why it is built this way. For setup see the
[guide](guide.md), for the HTTP endpoints the [API reference](api.md).

- [The big picture](#the-big-picture)
- [Packages](#packages)
- [Publishing](#publishing)
- [Stream lifecycle](#stream-lifecycle)
- [Key frames and codec changes](#key-frames-and-codec-changes)
- [An RTSP viewer's life](#an-rtsp-viewers-life)
- [Network paths](#network-paths)
- [Timeouts](#timeouts)
- [Design rules](#design-rules)

## The big picture

```mermaid
flowchart LR
    subgraph pubs["Publishers"]
        direction TB
        obs["OBS 30+"]
        br["browser<br/>/publish/{name}"]
        gst["gstreamer, ffmpeg 8"]
    end

    subgraph srv["whiptortsp: one Go binary"]
        direction LR
        whip["vdk format/whip<br/>one Session<br/>per publisher"]
        q[("GOP cache<br/>vdk av/pubsub")]
        v1["RTSP viewer"]
        v2["RTSP viewer"]
        whip --> q
        q --> v1
        q --> v2
    end

    subgraph players["RTSP clients"]
        direction TB
        ff["ffmpeg / ffplay"]
        nvr["VLC, NVR"]
    end

    obs -- "WHIP + SRTP" --> whip
    br -- "WHIP + SRTP" --> whip
    gst -- "WHIP + SRTP" --> whip
    v1 -- "RTP over TCP" --> ff
    v2 -- "RTP over TCP" --> nvr
```

The server never decodes or re-encodes video. RTP from the publisher is
depacketized into whole frames (access units), kept in a small per-stream
buffer and packetized again for every RTSP viewer. CPU use is dominated by
SRTP decryption, which is per publisher.

## Packages

```mermaid
flowchart TB
    main["main.go<br/>flags, config, wiring"]
    cfg["internal/config"]
    srv["internal/server<br/>pages, /api, mounts /whip/"]
    hub["internal/hub<br/>name → stream"]
    rtsp["internal/rtspserver<br/>RTSP over TCP"]
    whip["vdk format/whip<br/>Server, Session"]
    ps["vdk av/pubsub<br/>Queue"]
    pion["pion/webrtc v4"]

    main --> cfg
    main --> srv
    main --> rtsp
    main --> whip
    srv --> hub
    rtsp --> hub
    hub --> whip
    hub --> ps
    whip --> pion
```

`format/whip` lives in [vdk](https://github.com/deepch/vdk) so other
projects (WHIPtoHLS, your own) import the same ingest code. Each
`whip.Session` is an `av.Demuxer`: `Streams()` and `ReadPacket()`, like any
other vdk source.

## Publishing

```mermaid
sequenceDiagram
    participant P as Publisher (OBS)
    participant W as whip.Server
    participant S as whip.Session
    participant H as hub
    P->>W: POST /whip/live (SDP offer)
    W->>S: new PeerConnection, H.264 / Opus / G.711 only
    S-->>W: answer with ICE candidates (gathered ≤ 2 s)
    W-->>P: 201 Created, Location: /whip/live/{id}
    W->>H: OnPublish(session)
    P->>S: ICE, DTLS, then SRTP
    S->>P: RTCP PLI (key frame please)
    P->>S: key frame with SPS/PPS
    H->>S: Streams() returns codecs
    H->>H: stream "live" appears, queue starts
    P->>W: DELETE /whip/live/{id}
    W->>S: Close
    H->>H: stream removed, viewers disconnected
```

`Streams()` waits up to 10 s (`ProbeTimeout`) for every track to send
something usable. A track that sends nothing in time is left out, so a
publisher with a muted or missing microphone still goes live.

## Stream lifecycle

```mermaid
stateDiagram-v2
    [*] --> Offered: POST /whip/{name}
    Offered --> Connecting: 201 + answer
    Connecting --> Probing: ICE + DTLS up
    Connecting --> [*]: no connection in 30 s
    Probing --> Live: SPS + PPS seen
    Probing --> [*]: nothing in 10 s
    Live --> Live: new SPS/PPS (resolution change)
    Live --> [*]: DELETE, ICE failed, or a new publisher on the same name
```

## Key frames and codec changes

Browsers send a key frame only when asked. The session sends an RTCP PLI
at the start, after packet loss that NACK could not repair, and whenever
the last key frame is older than 2 s (`KeyFrameInterval`). OBS has its own
key frame interval and is rarely asked.

Chrome often starts at a low resolution and raises it a few seconds later
with new SPS/PPS. The session then returns `whip.ErrCodecChanged` once;
the hub takes the new codecs from `Streams()` and writes them to the queue
(`pubsub.Queue.WriteHeader`). RTSP viewers resume at the next key frame,
which carries the new SPS/PPS in band, so ffmpeg and VLC switch resolution
without reconnecting.

## An RTSP viewer's life

```mermaid
sequenceDiagram
    participant C as ffmpeg
    participant R as rtspserver
    participant Q as stream queue
    C->>R: OPTIONS, DESCRIBE rtsp://host:5541/live
    R-->>C: SDP: H264 (sprop-parameter-sets), opus/PCMA/PCMU
    C->>R: SETUP trackID=0, RTP/AVP/TCP interleaved=0-1
    C->>R: SETUP trackID=1, interleaved=2-3
    C->>R: PLAY
    R->>Q: cursor at the last key frame
    loop every frame
        Q-->>R: av.Packet
        R-->>C: $ channel length RTP
    end
    Note over R,C: publisher leaves → queue closed → connection closed
```

A viewer that asks for UDP gets `461 Unsupported Transport` and retries
over TCP. A viewer that falls behind skips to the newest key frame; it
never slows the publisher or other viewers. A viewer whose socket blocks
for 10 s is dropped.

## Network paths

```mermaid
flowchart LR
    pub["publisher"] -- "HTTP :8083<br/>offer / answer" --> s["server"]
    pub -- "UDP<br/>ephemeral, range,<br/>or webrtc_port" --> s
    pub -. "UDP via TURN<br/>(strict networks)" .-> turn["TURN"] -.-> s
    s -- "TCP :5541<br/>RTSP + RTP" --> v["viewers"]
```

Only the publisher needs a UDP path. Viewers use one TCP connection each.

## Timeouts

| What | Value | Where |
|---|---|---|
| Candidate gathering before the answer | 2 s | `whip.Options.GatherTimeout` |
| STUN request | 1 s | format/whip |
| Publisher must connect | 30 s | `whip.Options.ConnectTimeout` |
| First SPS/PPS and audio | 10 s | `whip.Options.ProbeTimeout` |
| Key frame request | every 2 s without one | `whip.Options.KeyFrameInterval` |
| Lost connection → failed | ~30 s | pion ICE defaults |
| RTSP connection before PLAY | 90 s without a request | rtspserver |
| RTSP write | 10 s | rtspserver |

## Design rules

- **No transcoding, no cgo.** One static binary; what the publisher
  encodes is what the viewer decodes.
- **Whole frames.** The session hands out access units, never RTP
  fragments, so any vdk muxer can take them.
- **Never block the publisher.** Viewers read from a queue with their own
  cursor; slow ones skip, they do not hold the stream back.
- **Boring API.** `format/whip` is a `Server` (an `http.Handler`) and a
  `Session` (an `av.Demuxer`); nothing else to learn.
