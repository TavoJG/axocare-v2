package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigurationValidation(t *testing.T) {
	base := `version: 1
device_id: aquarium-1
database: /var/lib/axocare/pi.db
water_id: 28-000000000001
shelly_url: http://192.0.2.50
upload_url: https://axocare.example.com/api/v1/device/telemetry
token_file: /etc/axocare/device.token
`
	for _, tc := range []struct {
		name, raw string
		ok        bool
	}{{"happy", base, true}, {"unknown", base + "typo: true\n", false}, {"multiple", base + "---\nversion: 1\n", false}, {"water discovery", strings.ReplaceAll(base, "28-000000000001", ""), false}, {"insecure upload", strings.ReplaceAll(base, "https://axocare", "http://axocare"), false}, {"unapproved LAN", base + "listen: 0.0.0.0:8080\n", false}, {"explicit LAN", base + "listen: 0.0.0.0:8080\nallow_lan: true\n", true}, {"duration", base + "sensor_interval: 10s\n", true}, {"invalid duration", base + "power_interval: 0s\n", false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.yaml")
			os.WriteFile(p, []byte(tc.raw), 0600)
			_, e := Load(p)
			if (e == nil) != tc.ok {
				t.Fatalf("load: %v", e)
			}
		})
	}
}
func TestCredentialPermissions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	os.WriteFile(p, []byte(strings.Repeat("a", 64)+"\n"), 0600)
	if token, e := ReadToken(p); e != nil || len(token) != 64 {
		t.Fatal("valid token rejected")
	}
	os.Chmod(p, 0644)
	if _, e := ReadToken(p); e == nil {
		t.Fatal("world-readable token accepted")
	}
	os.Chmod(p, 0600)
	os.WriteFile(p, []byte("short"), 0600)
	if _, e := ReadToken(p); e == nil {
		t.Fatal("short token accepted")
	}
}
