package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/XrayR-project/XrayR/panel"
)

var (
	cfgFile     string
	checkConfig bool
	rootCmd     = &cobra.Command{Use: "XrayR", SilenceUsage: true, RunE: func(_ *cobra.Command, _ []string) error { return run() }}
)

func init() {
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "config.yml", "Configuration file")
	rootCmd.Flags().BoolVar(&checkConfig, "check", false, "Validate local configuration without contacting panels or opening listeners")
}

func readConfig(filename string) (*panel.Config, error) {
	v := viper.New()
	v.SetConfigFile(filename)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	cfg := new(panel.Config)
	if err := v.UnmarshalExact(cfg); err != nil {
		return nil, fmt.Errorf("decode configuration: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func run() (err error) {
	showVersion()
	filename, err := filepath.Abs(cfgFile)
	if err != nil {
		return err
	}
	os.Setenv("XRAY_LOCATION_ASSET", filepath.Dir(filename))
	os.Setenv("XRAY_LOCATION_CONFIG", filepath.Dir(filename))
	cfg, err := readConfig(filename)
	if err != nil {
		return err
	}
	if checkConfig {
		if err := panel.Check(cfg); err != nil {
			return err
		}
		fmt.Println("Configuration is valid")
		return nil
	}
	log.SetReportCaller(cfg.LogConfig.Level == "debug")
	p := panel.New(cfg)
	if err := p.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.Close()) }()

	events := make(chan struct{}, 1)
	watch := viper.New()
	watch.SetConfigFile(filename)
	watch.OnConfigChange(func(_ fsnotify.Event) {
		select {
		case events <- struct{}{}:
		default:
		}
	})
	watch.WatchConfig()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var reload <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-events:
			timer.Reset(300 * time.Millisecond)
			reload = timer.C
		case <-reload:
			reload = nil
			next, err := readConfig(filename)
			if err == nil {
				err = p.Reload(next)
			}
			if err != nil {
				log.WithError(err).Error("Configuration reload failed")
				if !p.Running {
					return err
				}
				continue
			}
			log.SetReportCaller(next.LogConfig.Level == "debug")
			log.Info("Configuration reloaded")
		}
	}
}

func Execute() error { return rootCmd.Execute() }
