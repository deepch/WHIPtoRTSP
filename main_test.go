package main

import (
	"bytes"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/format/rtsp"
	"github.com/deepch/vdk/format/whip"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/deepch/WHIPtoRTSP/internal/hub"
	"github.com/deepch/WHIPtoRTSP/internal/rtspserver"
	"github.com/deepch/WHIPtoRTSP/internal/server"
)

var (
	testSPS = []byte{0x67, 0x42, 0xc0, 0x1e, 0xd9, 0x00, 0xa0, 0x3d, 0xa1, 0x00, 0x00, 0x03, 0x00, 0x01, 0x00, 0x00, 0x03, 0x00, 0x32, 0x0f, 0x16, 0x2e, 0x48}
	testPPS = []byte{0x68, 0xce, 0x3c, 0x80}
	testIDR = append([]byte{0x65, 0x88, 0x84}, bytes.Repeat([]byte{0x21}, 3000)...) // fragmented in RTP
	testP   = []byte{0x41, 0x9a, 0x02, 0x04}
)

func annexB(nalus ...[]byte) []byte {
	var b []byte
	for _, n := range nalus {
		b = append(b, 0, 0, 0, 1)
		b = append(b, n...)
	}
	return b
}

func avcc(n []byte) []byte {
	return append([]byte{byte(len(n) >> 24), byte(len(n) >> 16), byte(len(n) >> 8), byte(len(n))}, n...)
}

func loopback(se *webrtc.SettingEngine) {
	se.SetIncludeLoopbackCandidate(true)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEMulticastDNSMode(0)
}

// TestWHIPToRTSP publishes H264 and Opus over WHIP and reads them back
// with the vdk RTSP client.
func TestWHIPToRTSP(t *testing.T) {
	h := hub.New()
	ingest := whip.NewServer(whip.Options{Token: "t", OnPublish: h.Publish, NoDefaultSTUN: true, Configure: loopback})
	defer ingest.Close()
	hs := httptest.NewServer(ingest)
	defer hs.Close()
	rl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rs := &rtspserver.Server{Hub: h, User: "u", Password: "p"}
	go rs.Serve(rl)
	defer rs.Close()

	// Publisher.
	me := &webrtc.MediaEngine{}
	me.RegisterDefaultCodecs()
	se := webrtc.SettingEngine{}
	loopback(&se)
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	video, _ := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000}, "v", "obs")
	audio, _ := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "a", "obs")
	for _, tr := range []webrtc.TrackLocal{video, audio} {
		pc.AddTransceiverFromTrack(tr, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly})
	}
	offer, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(offer)
	<-gathered
	req, _ := http.NewRequest(http.MethodPost, hs.URL+"/whip/cam1", strings.NewReader(pc.LocalDescription().SDP))
	req.Header.Set("Content-Type", "application/sdp")
	req.Header.Set("Authorization", "Bearer t")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	answer, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST: %v %s", resp.Status, answer)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(answer)}); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			audio.WriteSample(media.Sample{Data: []byte{0xfc, 0xff, 0xfe}, Duration: 20 * time.Millisecond})
			if i%2 == 0 {
				data := annexB(testP)
				if i%20 == 0 {
					data = annexB(testSPS, testPPS, testIDR)
				}
				video.WriteSample(media.Sample{Data: data, Duration: 40 * time.Millisecond})
			}
		}
	}()

	// Wait for the stream to appear.
	deadline := time.Now().Add(15 * time.Second)
	for h.Get("cam1") == nil {
		if time.Now().After(deadline) {
			t.Fatal("stream not published")
		}
		time.Sleep(50 * time.Millisecond)
	}

	addr := rl.Addr().String()
	c, err := rtsp.DialTimeout("rtsp://u:p@"+addr+"/cam1", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.RtpTimeout = 5 * time.Second
	codecs, err := c.Streams()
	if err != nil {
		t.Fatal(err)
	}
	if len(codecs) != 2 || codecs[0].Type() != av.H264 || codecs[1].Type() != av.OPUS {
		t.Fatalf("codecs %v", codecs)
	}

	var keys, inter, opus int
	for keys < 2 || inter < 3 || opus < 10 {
		pkt, err := c.ReadPacket()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case pkt.Idx == 0 && pkt.IsKeyFrame:
			if !bytes.Contains(pkt.Data, avcc(testIDR)) {
				t.Fatalf("key frame of %d bytes lacks the IDR", len(pkt.Data))
			}
			keys++
		case pkt.Idx == 0:
			if !bytes.Equal(pkt.Data, avcc(testP)) {
				t.Fatalf("inter frame %x", pkt.Data)
			}
			inter++
		case pkt.Idx == 1:
			opus++
		}
	}
	if l := h.List(); len(l) != 1 || l[0].Viewers != 1 || l[0].Video != "H264 640x480" || l[0].Audio != "OPUS 48000 Hz" {
		t.Fatalf("list %+v", l)
	}
}

func TestRTSPNotFoundAndAuth(t *testing.T) {
	rl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rs := &rtspserver.Server{Hub: hub.New(), User: "u", Password: "p"}
	go rs.Serve(rl)
	defer rs.Close()
	for _, tt := range []struct{ req, want string }{
		{"DESCRIBE rtsp://x/none RTSP/1.0\r\nCSeq: 1\r\n\r\n", "RTSP/1.0 401"},
		{"DESCRIBE rtsp://x/none RTSP/1.0\r\nCSeq: 2\r\nAuthorization: Basic dTpw\r\n\r\n", "RTSP/1.0 404"},
		{"OPTIONS rtsp://x/none RTSP/1.0\r\nCSeq: 3\r\n\r\n", "RTSP/1.0 200"},
	} {
		c, err := net.Dial("tcp", rl.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, tt.req)
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 512)
		n, _ := c.Read(b)
		c.Close()
		if !strings.HasPrefix(string(b[:n]), tt.want) {
			t.Fatalf("%q: got %q", tt.req, b[:n])
		}
	}
}

func TestPages(t *testing.T) {
	h := hub.New()
	ingest := whip.NewServer(whip.Options{NoDefaultSTUN: true})
	defer ingest.Close()
	web, _ := fs.Sub(webFS, "web")
	srv, err := server.New(h, server.Options{WHIP: ingest, RTSPPort: "5541", TokenRequired: true, Web: web})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	for path, want := range map[string]string{
		"/":                    "Nothing is live yet",
		"/stream/live":         "rtsp://127.0.0.1:5541/live",
		"/publish/studio/cam1": `"/whip/studio/cam1"`,
		"/static/css/app.css":  "tailwindcss",
		"/static/js/app.js":    "setCodecPreferences",
		"/api/streams":         `"rtsp_port":"5541"`,
	} {
		resp, err := http.Get(hs.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), want) {
			t.Fatalf("GET %s: %v, want %q in %.300s", path, resp.Status, want, b)
		}
	}
	if resp, _ := http.Get(hs.URL + "/api/stream/none"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("api/stream/none: %v", resp.Status)
	}
	resp, err := http.Post(hs.URL+"/whip/live", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("POST /whip/live: %v, want the WHIP handler", resp.Status)
	}
}

func TestStreamName(t *testing.T) {
	for in, want := range map[string]string{"/whip/live": "live", "/whip/a/b/": "a/b", "/whip": "", "/whiplash": "whiplash"} {
		if got := hub.Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
}
