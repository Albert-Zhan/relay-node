// Package config embeds the same configuration examples shipped in releases.
package config

import "embed"

//go:embed *.yml.example
var templates embed.FS

// ReadTemplate returns the same minimal or backend reference example shipped
// in release archives. Protocol-specific profiles are unnecessary with RelayPanel.
func ReadTemplate(full bool) ([]byte, error) {
	filename := "config.yml.example"
	if full {
		filename = "config.full.yml.example"
	}
	return templates.ReadFile(filename)
}
