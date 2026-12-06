// WHIPtoRTSP takes a WebRTC stream published with WHIP (OBS, a browser,
// gstreamer) and serves it as RTSP, without ffmpeg and without
// transcoding.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/deepch/vdk/format/whip"

	"github.com/deepch/WHIPtoRTSP/internal/config"
	"github.com/deepch/WHIPtoRTSP/internal/hub"
	"github.com/deepch/WHIPtoRTSP/internal/rtspserver"
)

//go:embed web
var webFS embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	fl := flag.NewFlagSet("whiptortsp", flag.ContinueOnError)
	fl.SetOutput(stderr)
	path := fl.String("config", "config.json", "path to config.json")
	if err := fl.Parse(args); err != nil {
		return err
	}
	cfg, warnings, err := config.Load(*path)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		log.Print(w)
	}
	s := cfg.Server

	h := hub.New()
	opts := whip.Options{
		Token:         s.Token,
		OnPublish:     h.Publish,
		NoDefaultSTUN: s.NoDefaultSTUN,
		ICECandidates: s.ICECandidates,
		PortMin:       s.WebRTCPortMin,
		PortMax:       s.WebRTCPortMax,
	}
	if len(s.ICEServers) > 0 {
		opts.ICEServers = []whip.ICEServer{{URLs: s.ICEServers, Username: s.ICEUsername, Credential: s.ICECredential}}
	}
	if s.WebRTCPort != 0 {
		uc, err := net.ListenUDP("udp", &net.UDPAddr{Port: int(s.WebRTCPort)})
		if err != nil {
			return fmt.Errorf("webrtc_port: %w", err)
		}
		mux := webrtc.NewICEUDPMux(nil, uc)
		defer mux.Close()
		opts.Configure = func(se *webrtc.SettingEngine) { se.SetICEUDPMux(mux) }
		log.Printf("WebRTC media on UDP port %d", s.WebRTCPort)
	}
	ingest := whip.NewServer(opts)
	defer ingest.Close()

	rl, err := net.Listen("tcp", s.RTSPPort)
	if err != nil {
		return fmt.Errorf("rtsp_port: %w", err)
	}
	rs := &rtspserver.Server{Hub: h, User: s.RTSPUser, Password: s.RTSPPassword}
	go rs.Serve(rl)
	defer rs.Close()

	hs := &http.Server{Addr: s.HTTPPort, Handler: newMux(h, ingest, s), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Printf("WHIP on http://%s/whip/<name>, RTSP on rtsp://%s/<name>, status on http://%s/", local(s.HTTPPort), local(s.RTSPPort), local(s.HTTPPort))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newMux serves WHIP on /whip/<name>, the stream list on /api/streams
// and the status page on /.
func newMux(h *hub.Hub, ingest http.Handler, s config.Server) *http.ServeMux {
	web, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("/whip/", ingest)
	mux.HandleFunc("/api/streams", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"rtsp_port": rtspPort(s.RTSPPort), "token": s.Token != "", "streams": h.List()})
	})
	mux.Handle("/", http.FileServerFS(web))
	return mux
}

// local makes ":8083" printable as "127.0.0.1:8083".
func local(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

func rtspPort(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return port
}
