package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalOnlyConfigurationNeedsNoUploadCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	raw := `version: 1
device_id: aquarium-1
database: /var/lib/axocare/pi.db
water_id: 28-000000000001
shelly_url: http://192.0.2.50
upload_enabled: false
alerts_enabled: true
pushover_file: /etc/axocare/pushover.json
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.UploadEnabled || !c.AlertsEnabled {
		t.Fatal("local mode flags lost")
	}
	c.UploadEnabled = true
	if c.Validate() == nil {
		t.Fatal("remote mode accepted absent upload credentials")
	}
	c.UploadEnabled = false
	c.PublicOrigin = "https://example.com/path"
	if c.Validate() == nil {
		t.Fatal("non-origin allowed")
	}
}

func TestShellyCanBeExplicitlyExcluded(t *testing.T) {
	c := Defaults()
	c.Device = "aquarium-1"
	c.Database = "/var/lib/axocare/pi.db"
	c.WaterID = "28-000000000001"
	c.UploadEnabled = false
	c.ShellyEnabled = false
	if err := c.Validate(); err != nil {
		t.Fatalf("disabled Shelly required URL: %v", err)
	}
	c.ShellyEnabled = true
	if c.Validate() == nil {
		t.Fatal("enabled Shelly accepted an absent URL")
	}
}
