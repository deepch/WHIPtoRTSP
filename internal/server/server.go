// Package server serves the web pages, the JSON API and the WHIP endpoint.
package server

import (
	"encoding/json"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/deepch/WHIPtoRTSP/internal/hub"
)

// Options configure the server.
type Options struct {
	// WHIP is mounted on /whip/.
	WHIP http.Handler
	// RTSPPort is the port shown in rtsp:// URLs, e.g. "5541".
	RTSPPort string
	// TokenRequired shows a token field on the publish page.
	TokenRequired bool
	// ICEServers are given to the browser publisher. The server always
	// uses stun:stun.l.google.com:19302 too, so the browser gets it unless
	// NoDefaultSTUN.
	ICEServers    []string
	ICEUsername   string
	ICECredential string
	NoDefaultSTUN bool
	// Web holds templates/ and static/. Nil serves WHIP and the API only.
	Web fs.FS
}

// Server is the HTTP handler. Create it with New.
type Server struct {
	hub  *hub.Hub
	opts Options
	tmpl *template.Template
	mux  *http.ServeMux
}

// New builds the handler.
func New(h *hub.Hub, opts Options) (*Server, error) {
	s := &Server{hub: h, opts: opts, mux: http.NewServeMux()}
	if opts.WHIP != nil {
		s.mux.Handle("/whip/", opts.WHIP)
	}
	s.mux.HandleFunc("GET /api/streams", s.apiStreams)
	s.mux.HandleFunc("GET /api/stream/{name...}", s.apiStream)
	if opts.Web != nil {
		tmpl, err := template.ParseFS(opts.Web, "templates/*.tmpl")
		if err != nil {
			return nil, err
		}
		s.tmpl = tmpl
		static, err := fs.Sub(opts.Web, "static")
		if err != nil {
			return nil, err
		}
		s.mux.HandleFunc("GET /{$}", s.index)
		s.mux.HandleFunc("GET /stream/{name...}", s.stream)
		s.mux.HandleFunc("GET /publish", s.publishForm)
		s.mux.HandleFunc("GET /publish/{name...}", s.publish)
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	}
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	names := s.hub.Names()
	w.Header().Set("Cache-Control", "no-store")
	if len(names) > 0 {
		// 302, not 301: the list changes.
		http.Redirect(w, r, "/stream/"+pathEscape(names[0]), http.StatusFound)
		return
	}
	s.render(w, "index.tmpl", s.page(r, ""))
}

// stream is the page of one stream. It also renders for a stream that is
// not live (yet): the page waits for it.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	name := hub.Name(r.PathValue("name"))
	if name == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "stream.tmpl", s.page(r, name))
}

// publishForm takes ?name= from the header form.
func (s *Server) publishForm(w http.ResponseWriter, r *http.Request) {
	name := hub.Name(r.URL.Query().Get("name"))
	if name == "" {
		name = "live"
	}
	http.Redirect(w, r, "/publish/"+pathEscape(name), http.StatusFound)
}

func (s *Server) publish(w http.ResponseWriter, r *http.Request) {
	name := hub.Name(r.PathValue("name"))
	if name == "" {
		http.Redirect(w, r, "/publish/live", http.StatusFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "publish.tmpl", s.page(r, name))
}

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

func (s *Server) page(r *http.Request, name string) map[string]any {
	ice := []iceServer{}
	if !s.opts.NoDefaultSTUN {
		ice = append(ice, iceServer{URLs: []string{"stun:stun.l.google.com:19302"}})
	}
	if len(s.opts.ICEServers) > 0 {
		ice = append(ice, iceServer{URLs: s.opts.ICEServers, Username: s.opts.ICEUsername, Credential: s.opts.ICECredential})
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if strings.Contains(host, ":") { // IPv6
		host = "[" + host + "]"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return map[string]any{
		"Stream":        name,
		"Streams":       s.hub.Names(),
		"WHIPBase":      scheme + "://" + r.Host + "/whip/",
		"RTSPBase":      "rtsp://" + host + ":" + s.opts.RTSPPort + "/",
		"TokenRequired": s.opts.TokenRequired,
		"ICEServers":    ice,
	}
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("http: render %s: %v", name, err)
	}
}

func (s *Server) apiStreams(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rtsp_port": s.opts.RTSPPort, "streams": s.hub.List()})
}

func (s *Server) apiStream(w http.ResponseWriter, r *http.Request) {
	st := s.hub.Get(hub.Name(r.PathValue("name")))
	if st == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "stream is not live"})
		return
	}
	writeJSON(w, http.StatusOK, st.Info())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// pathEscape escapes each element of a stream name, keeping the slashes.
func pathEscape(name string) string {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
