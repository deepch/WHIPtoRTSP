// WHIPtoRTSP takes a WebRTC stream published with WHIP (OBS, a browser,
// gstreamer) and serves it as RTSP, without ffmpeg and without
// transcoding.
package main

import (
	"context"
	"embed"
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
	"github.com/deepch/WHIPtoRTSP/internal/server"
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
	cfg, err := loadConfig(args, stderr)
	if err != nil {
		return err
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

	web, _ := fs.Sub(webFS, "web")
	srv, err := server.New(h, server.Options{
		WHIP:          ingest,
		RTSPPort:      port(s.RTSPPort),
		TokenRequired: s.Token != "",
		ICEServers:    s.ICEServers,
		ICEUsername:   s.ICEUsername,
		ICECredential: s.ICECredential,
		NoDefaultSTUN: s.NoDefaultSTUN,
		Web:           web,
	})
	if err != nil {
		return err
	}
	hs := &http.Server{Addr: s.HTTPPort, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Printf("WHIP on http://%s/whip/<name>, RTSP on rtsp://%s/<name>, web UI on http://%s/", local(s.HTTPPort), local(s.RTSPPort), local(s.HTTPPort))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("shutting down")
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadConfig reads -config, or builds a config from flags when the default
// config.json does not exist.
func loadConfig(args []string, stderr io.Writer) (*config.Config, error) {
	fl := flag.NewFlagSet("whiptortsp", flag.ContinueOnError)
	fl.SetOutput(stderr)
	path := fl.String("config", "config.json", "path to the config file")
	listen := fl.String("listen", config.DefaultHTTPPort, "HTTP listen address (WHIP and web UI), used without a config file")
	rtsp := fl.String("rtsp", config.DefaultRTSPPort, "RTSP listen address, used without a config file")
	token := fl.String("token", "", "WHIP Bearer token, used without a config file")
	if err := fl.Parse(args); err != nil {
		return nil, err
	}
	explicit := false
	fl.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })

	cfg, warnings, err := config.Load(*path)
	for _, w := range warnings {
		log.Print(w)
	}
	switch {
	case err == nil:
		return cfg, nil
	case explicit || !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	log.Printf("%s not found, using flags", *path)
	cfg = &config.Config{Server: config.Server{HTTPPort: *listen, RTSPPort: *rtsp, Token: *token}}
	return cfg, cfg.Normalize()
}

// local makes ":8083" printable as "127.0.0.1:8083".
func local(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

func port(addr string) string {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return p
}
