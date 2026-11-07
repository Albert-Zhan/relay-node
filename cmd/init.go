package cmd

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	configtemplates "github.com/XrayR-project/XrayR/release/config"
	"github.com/spf13/cobra"
)

func init() { rootCmd.AddCommand(newInitCommand()) }

func newInitCommand() *cobra.Command {
	var profile, output string
	command := &cobra.Command{
		Use: "init", Short: "Create a minimal configuration without starting a node",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			filename := output
			if filename == "" {
				filename = cfgFile
			}
			public, shortID, err := createConfig(profile, filename)
			if err != nil {
				return err
			}
			command.Printf("Created configuration: %s\n", filename)
			command.Println("Edit ApiHost, ApiKey and NodeID. For TLS, also provide your certificate files.")
			if public != "" {
				command.Printf("REALITY public key: %s\nShort ID: %s\n", public, shortID)
				command.Println("Match the panel subscription to this public key, Short ID and configured server name.")
			}
			command.Println("Validate with XrayR --config <file> --check, then run without --check.")
			return nil
		},
	}
	command.Flags().StringVar(&profile, "profile", "sspanel-tls", "sspanel-tls, sspanel-reality, sspanel-ss2022 or full")
	command.Flags().StringVarP(&output, "output", "o", "", "Output file (defaults to --config, or config.yml); existing files are never overwritten")
	return command
}

func createConfig(profile, filename string) (public, shortID string, err error) {
	data, err := configtemplates.ReadTemplate(profile)
	if err != nil {
		return "", "", err
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".yml" && ext != ".yaml" {
		return "", "", errors.New("output file must have a .yml or .yaml extension")
	}
	if strings.EqualFold(strings.TrimSpace(profile), "sspanel-reality") {
		var private string
		private, public, err = x25519KeyPair("")
		if err != nil {
			return "", "", err
		}
		var id [8]byte
		if _, err := rand.Read(id[:]); err != nil {
			return "", "", err
		}
		shortID = hex.EncodeToString(id[:])
		data = bytes.ReplaceAll(data, []byte("REPLACE_WITH_YOUR_PRIVATE_KEY"), []byte(private))
		data = bytes.ReplaceAll(data, []byte("REPLACE_WITH_SHORT_ID"), []byte(shortID))
	}
	// Exclusive creation protects existing credentials and configuration. On a
	// partial write, remove only the file created by this call.
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", "", errors.New("configuration already exists; choose another --output file")
	}
	if err != nil {
		return "", "", fmt.Errorf("create configuration: %w", err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(filename)
		return "", "", fmt.Errorf("write configuration: %w", err)
	}
	return public, shortID, nil
}
