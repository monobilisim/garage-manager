// Package config loads garage-manager settings and limits.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/monobilisim/garage-manager/internal/size"
)

type Config struct {
	Endpoint   string `yaml:"endpoint"`
	Token      string `yaml:"token,omitempty"`
	TokenFile  string `yaml:"tokenFile,omitempty"`
	S3Endpoint string `yaml:"s3Endpoint"`
	Region     string `yaml:"region"`
	Limits     Limits `yaml:"limits"`
	API        API    `yaml:"api"`

	path string
	// endpoint and token as read from the file, so Save does not write env overrides.
	fileEndpoint, fileToken string
}

type Limits struct {
	Quota    QuotaLimits   `yaml:"quota"`
	Naming   NamingLimits  `yaml:"naming"`
	Warnings WarningLimits `yaml:"warnings"`
}

// API configures the read-only JSON API ("garage-manager serve").
type API struct {
	Listen      string `yaml:"listen"`
	TokenFile   string `yaml:"tokenFile,omitempty"`
	AllowRemote bool   `yaml:"allowRemote"`
}

// APIToken returns the API bearer token from GARAGE_MANAGER_API_TOKEN or api.tokenFile.
func (c *Config) APIToken() (string, error) {
	if v := os.Getenv("GARAGE_MANAGER_API_TOKEN"); v != "" {
		return v, nil
	}
	if c.API.TokenFile == "" {
		return "", errors.New("no API token: set GARAGE_MANAGER_API_TOKEN or api.tokenFile")
	}
	b, err := os.ReadFile(c.API.TokenFile)
	return strings.TrimSpace(string(b)), err
}

type QuotaLimits struct {
	// Required refuses bucket creation without a size quota.
	Required bool       `yaml:"required"`
	Min      size.Value `yaml:"min"`
	Max      size.Value `yaml:"max"`
	// Default is used when no quota is given. Empty means the user must give one.
	Default    size.Value `yaml:"default"`
	MaxObjects int64      `yaml:"maxObjects"`
}

type NamingLimits struct {
	// Customers lists allowed customer identifiers; bucket names must start with "<customer>-".
	Customers []string `yaml:"customers"`
	// Pattern is a regular expression the whole name must match.
	Pattern string `yaml:"pattern"`
	// Enforce is "error" (refuse) or "warn" (create and warn).
	Enforce string `yaml:"enforce"`
}

type WarningLimits struct {
	UsageWarnPercent int        `yaml:"usageWarnPercent"`
	UsageCritPercent int        `yaml:"usageCritPercent"`
	KeyExpiryDays    int        `yaml:"keyExpiryDays"`
	UnfinishedUpload size.Value `yaml:"unfinishedUploads"`
}

func Default() *Config {
	return &Config{
		Endpoint: "http://127.0.0.1:3903",
		Region:   "garage",
		API:      API{Listen: "127.0.0.1:8080"},
		Limits: Limits{
			Quota: QuotaLimits{Required: true, Min: 1 << 30, Max: 10 << 40},
			Naming: NamingLimits{
				Pattern: `^[a-z0-9][a-z0-9-]{2,62}$`,
				Enforce: "error",
			},
			Warnings: WarningLimits{UsageWarnPercent: 80, UsageCritPercent: 95, KeyExpiryDays: 14, UnfinishedUpload: 10 << 30},
		},
	}
}

// Paths returns the config locations checked in order.
func Paths() []string {
	var p []string
	if v := os.Getenv("GARAGE_MANAGER_CONFIG"); v != "" {
		p = append(p, v)
	}
	if dir, err := os.UserConfigDir(); err == nil {
		p = append(p, filepath.Join(dir, "garage-manager", "config.yaml"))
	}
	return append(p, "/etc/garage-manager.yaml")
}

// Load reads the given file, or the first existing default path. Environment variables override the file.
func Load(path string) (*Config, error) {
	c := Default()
	candidates := Paths()
	if path != "" {
		candidates = []string{path}
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) && path == "" {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(data, c); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		c.path = p
		break
	}
	if c.path == "" {
		c.path = candidates[0]
	}
	c.fileEndpoint, c.fileToken = c.Endpoint, c.Token
	if v := os.Getenv("GARAGE_ADMIN_ENDPOINT"); v != "" {
		c.Endpoint = v
	}
	if v := os.Getenv("GARAGE_ADMIN_TOKEN"); v != "" {
		c.Token = v
	}
	return c, nil
}

func (c *Config) Path() string { return c.path }

// AdminToken returns the token from config, env or token file.
func (c *Config) AdminToken() (string, error) {
	if c.Token != "" {
		return c.Token, nil
	}
	if c.TokenFile != "" {
		b, err := os.ReadFile(c.TokenFile)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	return "", errors.New("no admin token: set GARAGE_ADMIN_TOKEN, token or tokenFile")
}

// Save writes the config back to the file it was loaded from (mode 0600, it may hold a token).
func (c *Config) Save() error {
	out := *c
	out.Endpoint, out.Token = c.fileEndpoint, c.fileToken
	data, err := yaml.Marshal(&out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(c.path, data, 0o600)
}
