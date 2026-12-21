package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Version        int           `yaml:"version"`
	Device         string        `yaml:"device_id"`
	Database       string        `yaml:"database"`
	Listen         string        `yaml:"listen"`
	AllowLAN       bool          `yaml:"allow_lan"`
	WaterID        string        `yaml:"water_id"`
	W1Root         string        `yaml:"w1_root"`
	I2CBus         string        `yaml:"i2c_bus"`
	AHTAddress     uint16        `yaml:"aht_address"`
	BMPAddress     uint16        `yaml:"bmp_address"`
	ShellyEnabled  bool          `yaml:"shelly_enabled"`
	ShellyURL      string        `yaml:"shelly_url"`
	UploadEnabled  bool          `yaml:"upload_enabled"`
	PublicOrigin   string        `yaml:"public_origin"`
	PushoverFile   string        `yaml:"pushover_file"`
	AlertsEnabled  bool          `yaml:"alerts_enabled"`
	UploadURL      string        `yaml:"upload_url"`
	TokenFile      string        `yaml:"token_file"`
	SensorInterval time.Duration `yaml:"sensor_interval"`
	PowerInterval  time.Duration `yaml:"power_interval"`
	EnergyInterval time.Duration `yaml:"energy_interval"`
	UploadInterval time.Duration `yaml:"upload_interval"`
	Retention      time.Duration `yaml:"retention"`
	QueueBytes     int64         `yaml:"queue_bytes"`
	DatabaseBytes  int64         `yaml:"database_bytes"`
	ReserveBytes   int64         `yaml:"reserve_bytes"`
}

func Defaults() Config {
	return Config{Version: 1, UploadEnabled: true, ShellyEnabled: true, PublicOrigin: "https://axocare.example.com", Listen: "127.0.0.1:8080", W1Root: "/sys/bus/w1/devices", I2CBus: "/dev/i2c-1", AHTAddress: 0x38, BMPAddress: 0x77, SensorInterval: 10 * time.Second, PowerInterval: 5 * time.Second, EnergyInterval: time.Minute, UploadInterval: 30 * time.Second, Retention: 30 * 24 * time.Hour, QueueBytes: 2 << 30, DatabaseBytes: 8 << 30, ReserveBytes: 2 << 30}
}
func Load(path string) (Config, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return Config{}, e
	}
	c := Defaults()
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if e = d.Decode(&c); e != nil {
		return c, e
	}
	var extra any
	if e = d.Decode(&extra); e != io.EOF {
		return c, errors.New("configuration must contain one YAML document")
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if c.Version != 1 {
		return errors.New("unsupported configuration version")
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`).MatchString(c.Device) {
		return errors.New("invalid device_id")
	}
	if !regexp.MustCompile(`^28-[0-9a-f]{12}$`).MatchString(c.WaterID) {
		return errors.New("water_id must be an explicit 28- DS18B20 identity")
	}
	for _, p := range []string{c.Database, c.W1Root, c.I2CBus} {
		if !filepath.IsAbs(p) {
			return errors.New("database, credential, and device paths must be absolute")
		}
	}
	if c.UploadEnabled && !filepath.IsAbs(c.TokenFile) {
		return errors.New("upload token_file must be absolute")
	}
	if c.AlertsEnabled && !filepath.IsAbs(c.PushoverFile) {
		return errors.New("pushover_file must be absolute")
	}
	u, originErr := url.Parse(c.PublicOrigin)
	if originErr != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return errors.New("public_origin must be an HTTPS origin")
	}
	if c.AHTAddress != 0x38 || (c.BMPAddress != 0x76 && c.BMPAddress != 0x77) {
		return errors.New("unsupported I2C address")
	}
	host, _, e := net.SplitHostPort(c.Listen)
	if e != nil {
		return fmt.Errorf("listen: %w", e)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errors.New("listen requires a literal IP")
	}
	if !ip.IsLoopback() && !c.AllowLAN {
		return errors.New("LAN binding requires allow_lan and an operator-configured firewall")
	}
	for _, v := range []struct {
		raw    string
		remote bool
	}{{c.ShellyURL, false}, {c.UploadURL, true}} {
		if (v.remote && !c.UploadEnabled) || (!v.remote && !c.ShellyEnabled) {
			continue
		}
		u, e := url.Parse(v.raw)
		if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("invalid service URL")
		}
		if (v.remote && u.Scheme != "https") || (!v.remote && u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("uploader requires HTTPS; Shelly requires HTTP or HTTPS")
		}
		if !v.remote && u.Path != "" && u.Path != "/" {
			return errors.New("shelly_url must be an origin")
		}
	}
	if c.SensorInterval < 3*time.Second || c.PowerInterval < 3*time.Second || c.EnergyInterval < c.PowerInterval || c.UploadInterval < 30*time.Second {
		return errors.New("intervals exceed supported scheduling limits")
	}
	if c.Retention <= 0 || c.Retention > 30*24*time.Hour || c.QueueBytes < 262144 || c.QueueBytes > 2<<30 || c.DatabaseBytes < c.QueueBytes || c.DatabaseBytes > 8<<30 || c.ReserveBytes < 2<<30 {
		return errors.New("invalid retention or storage budgets")
	}
	return nil
}
func ReadToken(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", errors.New("cannot read device credential")
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("credential must be a private regular file (0600 or 0400)")
	}
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return "", errors.New("invalid credential file")
	}
	t := strings.TrimSpace(string(b))
	if len(t) < 32 || strings.ContainsAny(t, " \t\r\n") {
		return "", errors.New("credential must be an opaque token of at least 32 characters")
	}
	return t, nil
}
