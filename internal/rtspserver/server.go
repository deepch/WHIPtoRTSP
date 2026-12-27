// Package rtspserver serves the hub's streams over RTSP: OPTIONS,
// DESCRIBE, SETUP, PLAY, TEARDOWN, with RTP interleaved on the RTSP TCP
// connection. UDP requests get 461 Unsupported Transport, after which
// ffmpeg, VLC and gstreamer retry over TCP.
package rtspserver

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/deepch/WHIPtoRTSP/internal/hub"
)

// Server is an RTSP server for a hub.
type Server struct {
	Hub *hub.Hub
	// User and Password, when set, require Basic auth.
	User, Password string

	mu       sync.Mutex
	closed   bool
	listener net.Listener
	conns    map[*conn]struct{}
}

const (
	writeTimeout = 10 * time.Second
	readTimeout  = 90 * time.Second // RTSP sessions time out after 60s
	sessionTTL   = 60
)

// Serve accepts connections until the listener is closed.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		l.Close()
		return net.ErrClosed
	}
	s.listener = l
	s.conns = map[*conn]struct{}{}
	s.mu.Unlock()
	for {
		nc, err := l.Accept()
		if err != nil {
			return err
		}
		c := &conn{srv: s, nc: nc, r: bufio.NewReaderSize(nc, 4096), w: bufio.NewWriterSize(nc, 64<<10), tracks: map[int]int{}}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			nc.Close()
			return net.ErrClosed
		}
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		go func() {
			c.serve()
			s.mu.Lock()
			delete(s.conns, c)
			s.mu.Unlock()
		}()
	}
}

// Close stops the listener and drops every connection.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.listener != nil {
		err = s.listener.Close()
	}
	for c := range s.conns {
		c.nc.Close()
	}
	return err
}

type request struct {
	method string
	url    *url.URL
	header textproto.MIMEHeader
	body   []byte
}

type conn struct {
	srv *Server
	nc  net.Conn
	r   *bufio.Reader

	wmu sync.Mutex
	w   *bufio.Writer

	session string
	stream  *hub.Stream
	tracks  map[int]int // track index -> RTP channel
	playing bool
	stop    chan struct{}
}

func (c *conn) serve() {
	defer c.nc.Close()
	defer func() {
		if c.stop != nil {
			close(c.stop)
		}
	}()
	for {
		// While playing, clients need not send keep-alives (many NVRs
		// do not); a dead viewer is found by the write deadline instead.
		if c.playing {
			c.nc.SetReadDeadline(time.Time{})
		} else {
			c.nc.SetReadDeadline(time.Now().Add(readTimeout))
		}
		b, err := c.r.Peek(1)
		if err != nil {
			return
		}
		if b[0] == '$' { // interleaved RTCP from the client
			var h [4]byte
			if _, err := io.ReadFull(c.r, h[:]); err != nil {
				return
			}
			if _, err := c.r.Discard(int(h[2])<<8 | int(h[3])); err != nil {
				return
			}
			continue
		}
		req, err := c.readRequest()
		if err != nil {
			return
		}
		if !c.handle(req) {
			return
		}
	}
}

func (c *conn) readRequest() (*request, error) {
	tp := textproto.NewReader(c.r)
	line, err := tp.ReadLine()
	if err != nil {
		return nil, err
	}
	for line == "" { // stray CRLF between requests
		if line, err = tp.ReadLine(); err != nil {
			return nil, err
		}
	}
	parts := strings.Fields(line)
	if len(parts) != 3 || !strings.HasPrefix(parts[2], "RTSP/") {
		return nil, fmt.Errorf("bad request line %q", line)
	}
	u, err := url.Parse(parts[1])
	if err != nil {
		return nil, err
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil && len(h) == 0 {
		return nil, err
	}
	req := &request{method: parts[0], url: u, header: h}
	if n, _ := strconv.Atoi(h.Get("Content-Length")); n > 0 {
		if n > 64<<10 {
			return nil, errors.New("body too large")
		}
		req.body = make([]byte, n)
		if _, err := io.ReadFull(c.r, req.body); err != nil {
			return nil, err
		}
	}
	return req, nil
}

func (c *conn) reply(req *request, code int, status string, headers map[string]string, body string) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	fmt.Fprintf(c.w, "RTSP/1.0 %d %s\r\nCSeq: %s\r\nServer: WHIPtoRTSP\r\n", code, status, req.header.Get("CSeq"))
	if c.session != "" {
		fmt.Fprintf(c.w, "Session: %s;timeout=%d\r\n", c.session, sessionTTL)
	}
	for k, v := range headers {
		fmt.Fprintf(c.w, "%s: %s\r\n", k, v)
	}
	if body != "" {
		fmt.Fprintf(c.w, "Content-Length: %d\r\n", len(body))
	}
	c.w.WriteString("\r\n")
	c.w.WriteString(body)
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	return c.w.Flush()
}

// streamName is the URL path without the leading slash and a trailing
// track control ("/trackID=1").
func streamName(u *url.URL) (name string, track int) {
	p := strings.Trim(u.Path, "/")
	track = -1
	if i := strings.LastIndex(p, "/trackID="); i >= 0 {
		if n, err := strconv.Atoi(p[i+len("/trackID="):]); err == nil {
			p, track = p[:i], n
		}
	}
	return p, track
}

func (c *conn) authorized(req *request) bool {
	s := c.srv
	if s.User == "" {
		return true
	}
	v, ok := strings.CutPrefix(req.header.Get("Authorization"), "Basic ")
	if !ok {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil {
		return false
	}
	user, pass, _ := strings.Cut(string(raw), ":")
	return subtle.ConstantTimeCompare([]byte(user), []byte(s.User)) == 1 &&
		subtle.ConstantTimeCompare([]byte(pass), []byte(s.Password)) == 1
}

// handle answers one request; false closes the connection.
func (c *conn) handle(req *request) bool {
	if req.method == "OPTIONS" {
		return c.reply(req, 200, "OK", map[string]string{"Public": "OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN, GET_PARAMETER"}, "") == nil
	}
	if !c.authorized(req) {
		return c.reply(req, 401, "Unauthorized", map[string]string{"WWW-Authenticate": `Basic realm="WHIPtoRTSP"`}, "") == nil
	}
	name, track := streamName(req.url)

	switch req.method {
	case "DESCRIBE":
		st := c.srv.Hub.Get(name)
		if st == nil {
			return c.reply(req, 404, "Not Found", nil, "") == nil
		}
		sdp, err := describe(st.Codecs())
		if err != nil {
			log.Printf("rtsp %s: %v", name, err)
			return c.reply(req, 415, "Unsupported Media Type", nil, "") == nil
		}
		base := *req.url
		base.Path = "/" + name + "/"
		base.User = nil
		return c.reply(req, 200, "OK", map[string]string{"Content-Type": "application/sdp", "Content-Base": base.String()}, sdp) == nil

	case "SETUP":
		if c.playing {
			return c.reply(req, 455, "Method Not Valid in This State", nil, "") == nil
		}
		st := c.srv.Hub.Get(name)
		if st == nil {
			return c.reply(req, 404, "Not Found", nil, "") == nil
		}
		if c.stream != nil && c.stream != st {
			return c.reply(req, 459, "Aggregate Operation Not Allowed", nil, "") == nil
		}
		if track < 0 {
			track = 0
		}
		if track >= len(st.Codecs()) {
			return c.reply(req, 404, "Not Found", nil, "") == nil
		}
		transport := req.header.Get("Transport")
		if !strings.Contains(transport, "RTP/AVP/TCP") {
			return c.reply(req, 461, "Unsupported Transport", nil, "") == nil
		}
		ch := 2 * track
		if i := strings.Index(transport, "interleaved="); i >= 0 {
			v := transport[i+len("interleaved="):]
			if j := strings.IndexAny(v, "-;"); j >= 0 {
				v = v[:j]
			}
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < 255 {
				ch = n
			}
		}
		c.stream = st
		c.tracks[track] = ch
		if c.session == "" {
			b := make([]byte, 8)
			rand.Read(b)
			c.session = hex.EncodeToString(b)
		}
		return c.reply(req, 200, "OK", map[string]string{"Transport": fmt.Sprintf("RTP/AVP/TCP;unicast;interleaved=%d-%d", ch, ch+1)}, "") == nil

	case "PLAY":
		if c.stream == nil || len(c.tracks) == 0 {
			return c.reply(req, 455, "Method Not Valid in This State", nil, "") == nil
		}
		if c.playing {
			return c.reply(req, 200, "OK", nil, "") == nil
		}
		if err := c.reply(req, 200, "OK", map[string]string{"Range": "npt=0.000-"}, ""); err != nil {
			return false
		}
		c.playing = true
		c.stop = make(chan struct{})
		go c.play(c.stream, c.stop)
		return true

	case "GET_PARAMETER", "SET_PARAMETER":
		return c.reply(req, 200, "OK", nil, "") == nil

	case "TEARDOWN":
		c.reply(req, 200, "OK", nil, "")
		return false

	case "PAUSE":
		return c.reply(req, 501, "Not Implemented", nil, "") == nil
	}
	return c.reply(req, 405, "Method Not Allowed", map[string]string{"Allow": "OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN, GET_PARAMETER"}, "") == nil
}

// play copies the stream to the connection, from the last key frame,
// until the publisher leaves or the viewer goes away.
func (c *conn) play(st *hub.Stream, stop chan struct{}) {
	done := st.Viewer()
	defer done()
	defer c.nc.Close() // ends serve when the publisher leaves

	cur := st.Queue.Oldest()
	defer cur.Close()
	go func() {
		<-stop
		cur.Close()
	}()
	codecs, err := cur.Streams()
	if err != nil {
		return
	}
	pks := map[int]*packetizer{}
	for idx := range c.tracks {
		if idx < len(codecs) {
			if p := newPacketizer(codecs[idx]); p != nil {
				pks[idx] = p
			}
		}
	}
	buf := make([]byte, 0, 1500)
	for {
		pkt, err := cur.ReadPacket()
		if err != nil {
			return
		}
		p := pks[int(pkt.Idx)]
		if p == nil {
			continue
		}
		if pkt.IsKeyFrame {
			// New SPS/PPS go in front of key frames after a codec change.
			if cs, err := cur.Streams(); err == nil && int(pkt.Idx) < len(cs) {
				p.setCodec(cs[pkt.Idx])
			}
		}
		ch := c.tracks[int(pkt.Idx)]
		c.wmu.Lock()
		err = p.packetize(pkt, func(rtp []byte) error {
			buf = append(buf[:0], '$', byte(ch), byte(len(rtp)>>8), byte(len(rtp)))
			buf = append(buf, rtp...)
			_, err := c.w.Write(buf)
			return err
		})
		if err == nil {
			c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
			err = c.w.Flush()
		}
		c.wmu.Unlock()
		if err != nil {
			return
		}
	}
}
