package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	configtemplates "github.com/Albert-Zhan/relay-node/release/config"
	"github.com/spf13/cobra"
)

func init() { rootCmd.AddCommand(newInitCommand()) }

func newInitCommand() *cobra.Command {
	var output string
	var full bool
	command := &cobra.Command{
		Use: "init", Short: "Create a minimal configuration without starting a node",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			filename := output
			if filename == "" {
				filename = cfgFile
			}
			err := createConfig(full, filename)
			if err != nil {
				return err
			}
			command.Printf("Created configuration: %s\n", filename)
			command.Println("Edit LicenseCode, ApiHost, ApiKey and NodeID. Protocol and transport come from the panel.")
			command.Println("RelayPanel can provide managed TLS certificates; without its extension, TLS certificates default to certs/<NodeID>/fullchain.pem and privkey.pem beside the configuration.")
			command.Println("Validate with relay-node --config <file> --check, then run without --check.")
			return nil
		},
	}
	command.Flags().BoolVar(&full, "full", false, "Include optional backend settings")
	command.Flags().StringVarP(&output, "output", "o", "", "Output file (defaults to --config, or config.yml); existing files are never overwritten")
	return command
}

func createConfig(full bool, filename string) error {
	data, err := configtemplates.ReadTemplate(full)
	if err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".yml" && ext != ".yaml" {
		return errors.New("output file must have a .yml or .yaml extension")
	}

	// Exclusive creation protects existing credentials and configuration. On a
	// partial write, remove only the file created by this call.
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("configuration already exists; choose another --output file")
	}
	if err != nil {
		return fmt.Errorf("create configuration: %w", err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(filename)
		return fmt.Errorf("write configuration: %w", err)
	}
	return nil
}
