package cmd

import (
	"fmt"
	"runtime/debug"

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
	engine := ""
	if controller.AnyTLSEnabled() {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, dep := range info.Deps {
				if dep.Path == "github.com/sagernet/sing-box" {
					engine = " sing-box=" + dep.Version
					break
				}
			}
		}
	}
	fmt.Printf("%s %s (%s) commit=%s built=%s readiness=v1 anytls=%t%s\n", codename, version, intro, commit, buildTime, controller.AnyTLSEnabled(), engine)
}
