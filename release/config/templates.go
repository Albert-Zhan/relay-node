// Package config embeds the same configuration examples shipped in releases.
package config

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed *.yml.example
var templates embed.FS

// ReadTemplate returns a supported setup profile, without reading the current
// directory or contacting a panel. The files also serve as operator examples.
func ReadTemplate(profile string) ([]byte, error) {
	var filename string
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "sspanel-tls":
		filename = "config.yml.example"
	case "sspanel-reality":
		filename = "config.sspanel-reality.yml.example"
	case "sspanel-ss2022":
		filename = "config.sspanel-ss2022.yml.example"
	case "full":
		filename = "config.full.yml.example"
	default:
		return nil, fmt.Errorf("unknown profile; use sspanel-tls, sspanel-reality, sspanel-ss2022 or full")
	}
	return templates.ReadFile(filename)
}
