package cmd

import (
	"fmt"

	"github.com/Albert-Zhan/relay-node/service/controller"

	"github.com/spf13/cobra"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
	codename  = "RelayNode"
	intro     = "RelayPanel node backend powered by Xray-core"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print current version of RelayNode",
		Run: func(cmd *cobra.Command, args []string) {
			showVersion()
		},
	})
}

func showVersion() {
	fmt.Printf("%s %s (%s) commit=%s built=%s anytls=%t\n", codename, version, intro, commit, buildTime, controller.AnyTLSEnabled())
}
