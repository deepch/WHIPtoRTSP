package rtspserver

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/codec/h264parser"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
)

const mtu = 1400

// media describes how a codec goes into RTP and SDP.
type media struct {
	kind    string // "video" or "audio"
	pt      uint8
	clock   uint32
	rtpmap  string
	fmtp    string
	payload rtp.Payloader
}

func mediaFor(c av.CodecData) (*media, error) {
	switch c.Type() {
	case av.H264:
		h, ok := c.(h264parser.CodecData)
		if !ok {
			return nil, fmt.Errorf("H264 codec data %T", c)
		}
		sps, pps := h.SPS(), h.PPS()
		fmtp := "packetization-mode=1"
		if len(sps) >= 4 {
			fmtp += ";profile-level-id=" + strings.ToUpper(hex.EncodeToString(sps[1:4]))
		}
		fmtp += ";sprop-parameter-sets=" + base64.StdEncoding.EncodeToString(sps) + "," + base64.StdEncoding.EncodeToString(pps)
		return &media{kind: "video", pt: 96, clock: 90000, rtpmap: "H264/90000", fmtp: fmtp, payload: &codecs.H264Payloader{}}, nil
	case av.OPUS:
		m := &media{kind: "audio", pt: 97, clock: 48000, rtpmap: "opus/48000/2", payload: &codecs.OpusPayloader{}}
		if a, ok := c.(av.AudioCodecData); ok && a.ChannelLayout().Count() == 2 {
			m.fmtp = "sprop-stereo=1"
		}
		return m, nil
	case av.PCM_ALAW:
		return &media{kind: "audio", pt: 8, clock: 8000, rtpmap: "PCMA/8000", payload: &codecs.G711Payloader{}}, nil
	case av.PCM_MULAW:
		return &media{kind: "audio", pt: 0, clock: 8000, rtpmap: "PCMU/8000", payload: &codecs.G711Payloader{}}, nil
	}
	return nil, fmt.Errorf("codec %v cannot go to RTSP", c.Type())
}

// describe builds the DESCRIBE answer. Track i has control trackID=i.
func describe(cs []av.CodecData) (string, error) {
	var b strings.Builder
	b.WriteString("v=0\r\no=- 0 0 IN IP4 0.0.0.0\r\ns=WHIPtoRTSP\r\nc=IN IP4 0.0.0.0\r\nt=0 0\r\na=control:*\r\na=range:npt=0-\r\n")
	n := 0
	for i, c := range cs {
		m, err := mediaFor(c)
		if err != nil {
			continue
		}
		n++
		fmt.Fprintf(&b, "m=%s 0 RTP/AVP %d\r\na=rtpmap:%d %s\r\n", m.kind, m.pt, m.pt, m.rtpmap)
		if m.fmtp != "" {
			fmt.Fprintf(&b, "a=fmtp:%d %s\r\n", m.pt, m.fmtp)
		}
		fmt.Fprintf(&b, "a=control:trackID=%d\r\n", i)
	}
	if n == 0 {
		return "", fmt.Errorf("no codec RTSP can carry")
	}
	return b.String(), nil
}

// packetizer turns one track's packets into RTP for one viewer.
type packetizer struct {
	m      *media
	sps    []byte
	pps    []byte
	ssrc   uint32
	seq    uint16
	offset uint32
}

func newPacketizer(c av.CodecData) *packetizer {
	m, err := mediaFor(c)
	if err != nil {
		return nil
	}
	var r [8]byte
	rand.Read(r[:])
	p := &packetizer{m: m, ssrc: binary.BigEndian.Uint32(r[:4]), seq: binary.BigEndian.Uint16(r[4:6])}
	if h, ok := c.(h264parser.CodecData); ok {
		p.sps, p.pps = h.SPS(), h.PPS()
	}
	return p
}

// setCodec takes new H264 parameter sets.
func (p *packetizer) setCodec(c av.CodecData) {
	if h, ok := c.(h264parser.CodecData); ok {
		p.sps, p.pps = h.SPS(), h.PPS()
	}
}

func (p *packetizer) timestamp(t time.Duration) uint32 {
	return p.offset + uint32(int64(t)*int64(p.m.clock)/int64(time.Second))
}

// packetize calls write for each RTP packet of pkt.
func (p *packetizer) packetize(pkt av.Packet, write func([]byte) error) error {
	data := pkt.Data
	if p.m.kind == "video" {
		data = annexB(pkt.Data, pkt.IsKeyFrame, p.sps, p.pps)
	}
	payloads := p.m.payload.Payload(mtu-12, data)
	ts := p.timestamp(pkt.Time)
	for i, pl := range payloads {
		r := rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				Marker:         i == len(payloads)-1 && p.m.kind == "video",
				PayloadType:    p.m.pt,
				SequenceNumber: p.seq,
				Timestamp:      ts,
				SSRC:           p.ssrc,
			},
			Payload: pl,
		}
		p.seq++
		b, err := r.Marshal()
		if err != nil {
			return err
		}
		if err := write(b); err != nil {
			return err
		}
	}
	return nil
}

// annexB turns an AVCC access unit into Annex-B for the payloader, with
// SPS and PPS in front of key frames.
func annexB(avcc []byte, key bool, sps, pps []byte) []byte {
	out := make([]byte, 0, len(avcc)+len(sps)+len(pps)+16)
	if key && len(sps) > 0 && len(pps) > 0 {
		out = append(out, 0, 0, 0, 1)
		out = append(out, sps...)
		out = append(out, 0, 0, 0, 1)
		out = append(out, pps...)
	}
	for len(avcc) >= 4 {
		n := int(binary.BigEndian.Uint32(avcc))
		avcc = avcc[4:]
		if n <= 0 || n > len(avcc) {
			break
		}
		out = append(out, 0, 0, 0, 1)
		out = append(out, avcc[:n]...)
		avcc = avcc[n:]
	}
	return out
}
