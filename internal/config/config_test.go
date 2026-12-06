package config

import "testing"

func TestParse(t *testing.T) {
	cfg, warnings, err := Parse([]byte(`{"server":{"http_port":"9000","token":"x","typo":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.HTTPPort != ":9000" || cfg.Server.RTSPPort != DefaultRTSPPort || cfg.Server.Token != "x" {
		t.Fatalf("%+v", cfg.Server)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings %v", warnings)
	}
	for _, bad := range []string{
		`{"server":{"webrtc_port_min":2000,"webrtc_port_max":1000}}`,
		`{"server":{"rtsp_user":"u"}}`,
		`{`,
	} {
		if _, _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestShippedConfig(t *testing.T) {
	if _, warnings, err := Load("../../config.json"); err != nil || len(warnings) > 0 {
		t.Fatal(err, warnings)
	}
}
