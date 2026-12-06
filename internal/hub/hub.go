// Package hub keeps the live streams: one WHIP publisher each, any number
// of RTSP viewers reading from a packet queue.
package hub

import (
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/pubsub"
	"github.com/deepch/vdk/format/whip"
)

// Stream is one published stream.
type Stream struct {
	Name    string
	Codecs  []av.CodecData
	Started time.Time
	Queue   *pubsub.Queue

	session *whip.Session
	viewers atomic.Int32
	packets atomic.Int64
	bytes   atomic.Int64
}

// Viewer counts an RTSP viewer until the returned func is called.
func (s *Stream) Viewer() (done func()) {
	s.viewers.Add(1)
	var once sync.Once
	return func() { once.Do(func() { s.viewers.Add(-1) }) }
}

// Info is the status of a stream, as the status page shows it.
type Info struct {
	Name      string    `json:"name"`
	Codecs    []string  `json:"codecs"`
	Started   time.Time `json:"started"`
	Publisher string    `json:"publisher"`
	UserAgent string    `json:"user_agent"`
	Viewers   int       `json:"viewers"`
	Packets   int64     `json:"packets"`
	Bytes     int64     `json:"bytes"`
}

// Hub maps stream names to streams.
type Hub struct {
	mu      sync.Mutex
	streams map[string]*Stream
}

// New creates an empty hub.
func New() *Hub {
	return &Hub{streams: map[string]*Stream{}}
}

// Name turns a WHIP path ("/whip/live") into a stream name ("live").
func Name(path string) string {
	path = strings.Trim(path, "/")
	if rest, ok := strings.CutPrefix(path, "whip/"); ok {
		path = rest
	} else if path == "whip" {
		path = ""
	}
	return strings.Trim(path, "/")
}

// Get returns the stream or nil.
func (h *Hub) Get(name string) *Stream {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.streams[name]
}

// List returns the status of every stream, sorted by name.
func (h *Hub) List() []Info {
	h.mu.Lock()
	all := make([]*Stream, 0, len(h.streams))
	for _, s := range h.streams {
		all = append(all, s)
	}
	h.mu.Unlock()
	out := make([]Info, 0, len(all))
	for _, s := range all {
		i := Info{
			Name:      s.Name,
			Started:   s.Started,
			Publisher: s.session.RemoteAddr(),
			UserAgent: s.session.UserAgent(),
			Viewers:   int(s.viewers.Load()),
			Packets:   s.packets.Load(),
			Bytes:     s.bytes.Load(),
		}
		for _, c := range s.Codecs {
			i.Codecs = append(i.Codecs, describe(c))
		}
		out = append(out, i)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

func describe(c av.CodecData) string {
	if v, ok := c.(av.VideoCodecData); ok {
		return c.Type().String() + " " + itoa(v.Width()) + "x" + itoa(v.Height())
	}
	if a, ok := c.(av.AudioCodecData); ok {
		return c.Type().String() + " " + itoa(a.SampleRate()) + " Hz"
	}
	return c.Type().String()
}

func itoa(n int) string { return strconv.Itoa(n) }

// Publish runs a WHIP session until it ends: it waits for the codecs,
// takes the stream name (a newer publisher replaces an older one) and
// copies packets into the queue.
func (h *Hub) Publish(sess *whip.Session) {
	defer sess.Close()
	name := Name(sess.Path())
	if name == "" {
		log.Printf("whip %s: no stream name in %q, use /whip/<name>", sess.RemoteAddr(), sess.Path())
		return
	}
	codecs, err := sess.Streams()
	if err != nil {
		log.Printf("whip %s: %v", name, err)
		return
	}
	q := pubsub.NewQueue()
	q.SetMaxGopCount(1)
	if err := q.WriteHeader(codecs); err != nil {
		log.Printf("whip %s: %v", name, err)
		return
	}
	s := &Stream{Name: name, Codecs: codecs, Started: time.Now(), Queue: q, session: sess}

	h.mu.Lock()
	old := h.streams[name]
	h.streams[name] = s
	h.mu.Unlock()
	if old != nil {
		log.Printf("whip %s: new publisher %s replaces %s", name, sess.RemoteAddr(), old.session.RemoteAddr())
		old.session.Close()
	}
	log.Printf("whip %s: publishing from %s (%s), %v", name, sess.RemoteAddr(), sess.UserAgent(), codecTypes(codecs))

	defer func() {
		q.Close()
		h.mu.Lock()
		if h.streams[name] == s {
			delete(h.streams, name)
		}
		h.mu.Unlock()
	}()
	for {
		pkt, err := sess.ReadPacket()
		if err != nil {
			log.Printf("whip %s: ended: %v", name, err)
			return
		}
		s.packets.Add(1)
		s.bytes.Add(int64(len(pkt.Data)))
		if err := q.WritePacket(pkt); err != nil {
			return
		}
	}
}

func codecTypes(codecs []av.CodecData) []string {
	var out []string
	for _, c := range codecs {
		out = append(out, describe(c))
	}
	return out
}
