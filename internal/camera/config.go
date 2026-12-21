package camera

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Listen       string `yaml:"listen"`
	Origin       string `yaml:"public_origin"`
	Device       string `yaml:"device"`
	Directory    string `yaml:"directory"`
	Database     string `yaml:"database"`
	FFmpeg       string `yaml:"ffmpeg"`
	InputFormat  string `yaml:"input_format"`
	Codec        string `yaml:"codec"`
	MonthlyBytes int64  `yaml:"monthly_bytes"`
}

func Defaults() Config {
	return Config{Listen: "127.0.0.1:8081", Origin: "https://axocare.example.com", Device: "/dev/video0", Directory: "/run/axocare-camera", Database: "/var/lib/axocare-camera/budget.db", FFmpeg: "/usr/bin/ffmpeg", Codec: "libx264", MonthlyBytes: 100 << 30}
}
func Load(path string) (Config, error) {
	c := Defaults()
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err = decoder.Decode(&c); err != nil {
		return c, err
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return c, errors.New("camera configuration must be one YAML document")
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("camera listen must be loopback")
	}
	u, err := url.Parse(c.Origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return errors.New("camera public_origin must be an HTTPS origin")
	}
	for _, path := range []string{c.Device, c.Directory, c.Database, c.FFmpeg} {
		if !filepath.IsAbs(path) || filepath.Clean(path) == "/" {
			return errors.New("camera paths must be absolute non-root paths")
		}
	}
	if c.Codec != "libx264" && c.Codec != "h264_v4l2m2m" && c.Codec != "copy" {
		return errors.New("unsupported camera encoder")
	}
	if c.InputFormat != "" && c.InputFormat != "mjpeg" && c.InputFormat != "yuyv422" && c.InputFormat != "h264" {
		return errors.New("unsupported USB input format")
	}
	if c.Codec == "copy" && c.InputFormat != "h264" {
		return errors.New("stream copy requires verified native H.264 input")
	}
	if c.MonthlyBytes < 1 || c.MonthlyBytes > 100<<30 {
		return errors.New("camera monthly budget must be 1..100 GiB")
	}
	return nil
}
