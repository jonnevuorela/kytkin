// Package servicespec reads Kytkin service packages.
//
// A service package is a directory containing a Docker Compose file with a
// top-level x-kytkin metadata block. Compose ignores the x-kytkin key; Kytkin
// uses it for titles, icons, optional inputs, endpoints and sleep inhibition.
package servicespec

import (
	"encoding/base64"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Input describes one configurable value of a service package.
type Input struct {
	Key         string `yaml:"key" json:"key"`
	Label       string `yaml:"label" json:"label"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Type        string `yaml:"type,omitempty" json:"type,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
}

// Endpoint is a link shown on a service card.
type Endpoint struct {
	Label string `yaml:"label" json:"label"`
	URL   string `yaml:"url" json:"url"`
}

// Metadata is the top-level x-kytkin block of a compose file.
type Metadata struct {
	APIVersion   string     `yaml:"apiVersion"`
	Title        string     `yaml:"title"`
	Description  string     `yaml:"description"`
	Icon         string     `yaml:"icon"`
	Version      string     `yaml:"version"`
	Inputs       []Input    `yaml:"inputs"`
	Requires     []string   `yaml:"requires"`
	Inhibit      string     `yaml:"inhibit"`
	InhibitCheck string     `yaml:"inhibitCheck"`
	Endpoints    []Endpoint `yaml:"endpoints"`
}

// Compose is the subset of a compose file Kytkin reads.
type Compose struct {
	Metadata Metadata       `yaml:"x-kytkin"`
	Services map[string]any `yaml:"services"`
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidateName reports whether name is a safe service directory name.
func ValidateName(name string) bool {
	return nameRE.MatchString(name)
}

// Parse reads the x-kytkin metadata from a compose document.
func Parse(data []byte) (Compose, error) {
	var c Compose
	if err := yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("invalid compose yaml: %w", err)
	}
	if len(c.Services) == 0 {
		return c, fmt.Errorf("compose file has no services")
	}
	return c, nil
}

// Load reads compose.yaml from a service package directory.
func Load(dir string) (Metadata, []byte, error) {
	path := filepath.Join(dir, "compose.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, nil, err
	}
	c, err := Parse(data)
	if err != nil {
		return Metadata{}, data, err
	}
	return c.Metadata, data, nil
}

// IconURI reads the icon referenced by metadata and returns a data URI.
// It returns an empty string when no usable icon is present.
func IconURI(dir string, meta Metadata) string {
	if meta.Icon == "" || strings.Contains(meta.Icon, "://") {
		return ""
	}
	clean := filepath.Clean(meta.Icon)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil || len(data) > 512*1024 {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(clean))
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		switch ext {
		case ".svg":
			mimeType = "image/svg+xml"
		case ".png":
			mimeType = "image/png"
		default:
			mimeType = "application/octet-stream"
		}
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// EffectiveInhibit returns the sleep-inhibit policy: while-running by default
// for enabled services, unless explicitly disabled or set to activity.
func (m Metadata) EffectiveInhibit() string {
	switch strings.ToLower(strings.TrimSpace(m.Inhibit)) {
	case "false", "never", "off":
		return "false"
	case "activity":
		return "activity"
	default:
		return "while-running"
	}
}
