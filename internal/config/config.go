// Package config loads config.json.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config is the content of config.json.
type Config struct {
	Server Server `json:"server"`
}

// Server holds the HTTP, RTSP and WebRTC settings.
type Server struct {
	// HTTPPort serves WHIP (/whip/<name>) and the status page.
	HTTPPort string `json:"http_port"`
	// RTSPPort serves rtsp://host:port/<name>.
	RTSPPort string `json:"rtsp_port"`

	// Token, when set, must be sent by the publisher as a Bearer token
	// (OBS: "Bearer Token" field).
	Token string `json:"token"`

	// RTSPUser and RTSPPassword, when set, protect RTSP with Basic auth.
	RTSPUser     string `json:"rtsp_user"`
	RTSPPassword string `json:"rtsp_password"`

	// ICEServers are STUN/TURN URLs added to stun:stun.l.google.com:19302.
	ICEServers    []string `json:"ice_servers"`
	ICEUsername   string   `json:"ice_username"`
	ICECredential string   `json:"ice_credential"`
	// NoDefaultSTUN leaves the Google STUN server out (LAN only).
	NoDefaultSTUN bool `json:"no_default_stun"`
	// ICECandidates are public IPs announced as host candidates (1:1 NAT,
	// Docker bridge network, cloud VMs).
	ICECandidates []string `json:"ice_candidates"`
	// WebRTCPortMin and WebRTCPortMax limit the UDP ports used for media.
	WebRTCPortMin uint16 `json:"webrtc_port_min"`
	WebRTCPortMax uint16 `json:"webrtc_port_max"`
	// WebRTCPort puts every publisher on this one UDP port. Excludes the
	// min/max range.
	WebRTCPort uint16 `json:"webrtc_port"`
}

// Defaults for empty fields.
const (
	DefaultHTTPPort = ":8083"
	DefaultRTSPPort = ":5541"
)

// Load reads a JSON config file. Unknown keys are returned as warnings.
func Load(path string) (*Config, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return Parse(data)
}

// Parse decodes and validates config JSON.
func Parse(data []byte) (*Config, []string, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	var warnings []string
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&Config{}); err != nil {
		warnings = append(warnings, "config: "+err.Error())
	}

	if err := cfg.Normalize(); err != nil {
		return nil, nil, err
	}
	return &cfg, warnings, nil
}

// Normalize fills defaults and validates.
func (cfg *Config) Normalize() error {
	s := &cfg.Server
	s.HTTPPort = addr(s.HTTPPort, DefaultHTTPPort)
	s.RTSPPort = addr(s.RTSPPort, DefaultRTSPPort)
	if s.WebRTCPortMin > s.WebRTCPortMax {
		return errors.New("config: webrtc_port_min is above webrtc_port_max")
	}
	if (s.RTSPUser == "") != (s.RTSPPassword == "") {
		return errors.New("config: set both rtsp_user and rtsp_password, or neither")
	}
	return nil
}

// addr accepts ":8083", "127.0.0.1:8083" or a bare "8083".
func addr(a, def string) string {
	a = strings.TrimSpace(a)
	if a == "" {
		return def
	}
	if !strings.Contains(a, ":") {
		return ":" + a
	}
	return a
}
