package cmd

import (
	"fmt"
	"runtime/debug"

	"github.com/spf13/cobra"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
	codename  = "RelayNode"
	intro     = "RelayPanel node backend powered by Xray-core and sing-box"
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
	engine := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/sagernet/sing-box" {
				engine = dep.Version
				break
			}
		}
	}
	fmt.Printf("%s %s (%s) commit=%s built=%s readiness=v1 sing-box=%s\n", codename, version, intro, commit, buildTime, engine)
}
