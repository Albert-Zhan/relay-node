package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/internal/license"
	"github.com/Albert-Zhan/relay-node/panel"
	"github.com/fsnotify/fsnotify"
	"github.com/go-viper/mapstructure/v2"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

var (
	cfgFile     string
	checkConfig bool
	preflight   bool
	rootCmd     = &cobra.Command{Use: "relay-node", SilenceUsage: true, RunE: func(_ *cobra.Command, _ []string) error { return run() }}
)

func init() {
	rootCmd.Flags().BoolVar(&preflight, "preflight", false, "Authorize, fetch and compile panel configuration without opening listeners (stop the running node first)")
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "config.yml", "Configuration file")
	rootCmd.Flags().BoolVar(&checkConfig, "check", false, "Validate local configuration without contacting panels or opening listeners")
	rootCmd.MarkFlagsMutuallyExclusive("check", "preflight")
}

type nodeConfig struct {
	*panel.Config
	LicenseCode string
}

func readConfig(filename string) (*nodeConfig, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".yml" && ext != ".yaml" {
		return nil, fmt.Errorf("configuration file must end with .yml or .yaml")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("read configuration: invalid YAML")
	}
	cfg := panel.NewFileConfig()
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{Result: cfg, ErrorUnused: true, TagName: "mapstructure", DecodeHook: strictConfigNumbers})
	if err != nil {
		return nil, err
	}
	if err := decoder.Decode(fields); err != nil {
		// mapstructure errors can echo unknown map keys from untrusted YAML.
		return nil, fmt.Errorf("decode configuration: unsupported fields or invalid values; use LicenseCode and ApiHost/MachineID/MachineToken (see docs/configuration.md)")
	}
	directory, err := filepath.Abs(filepath.Dir(filename))
	if err != nil {
		return nil, err
	}
	if err := license.ValidateCode(cfg.LicenseCode); err != nil {
		return nil, err
	}
	runtime, err := cfg.RuntimeConfig(directory)
	if err != nil {
		return nil, err
	}
	return &nodeConfig{Config: runtime, LicenseCode: cfg.LicenseCode}, nil
}

// Do not truncate fractional ports/IDs or wrap negative/oversized integers.
func strictConfigNumbers(from, to reflect.Type, value any) (any, error) {
	if from == nil || to == nil {
		return value, nil
	}
	kind := to.Kind()
	if kind < reflect.Int || kind > reflect.Uint64 {
		return value, nil
	}
	v := reflect.ValueOf(value)
	if from.Kind() == reflect.Float32 || from.Kind() == reflect.Float64 {
		return nil, fmt.Errorf("expected an integer")
	}
	unsigned := kind >= reflect.Uint
	target := reflect.Zero(to)
	if from.Kind() >= reflect.Int && from.Kind() <= reflect.Int64 {
		n := v.Int()
		if unsigned {
			if n < 0 || target.OverflowUint(uint64(n)) {
				return nil, fmt.Errorf("integer out of range")
			}
		} else if target.OverflowInt(n) {
			return nil, fmt.Errorf("integer out of range")
		}
	}
	if from.Kind() >= reflect.Uint && from.Kind() <= reflect.Uint64 {
		n := v.Uint()
		if unsigned {
			if target.OverflowUint(n) {
				return nil, fmt.Errorf("integer out of range")
			}
		} else if n > 1<<63-1 || target.OverflowInt(int64(n)) {
			return nil, fmt.Errorf("integer out of range")
		}
	}
	return value, nil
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
		if err := panel.Check(cfg.Config); err != nil {
			return err
		}
		fmt.Println("Configuration is valid")
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	client, err := license.NewClient(license.BuildURL, license.BuildPublicKey)
	if err != nil {
		return err
	}
	panelIPs, err := resolvePanelIPs(ctx, cfg.Config, net.DefaultResolver.LookupNetIP)
	if err != nil {
		return err
	}
	active, stopLicense, err := client.Start(ctx, cfg.LicenseCode, panelIPs)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("authorize RelayNode: %w", err)
	}
	defer stopLicense()
	log.SetReportCaller(cfg.LogConfig.Level == "debug")
	p := panel.NewWithContext(active, cfg.Config)
	if preflight {
		if err := p.Preflight(); err != nil {
			return err
		}
		if active.Err() != nil {
			return licenseStopError(active)
		}
		fmt.Println("Authorized preflight passed: panel configuration, routing resources, certificates and local storage. Live forwarding, UDP, playback and license-expiry recovery still require acceptance tests.")
		return nil
	}
	if err := p.Start(); err != nil {
		if active.Err() != nil {
			return licenseStopError(active)
		}
		return err
	}
	defer func() { err = errors.Join(err, p.Close()) }()

	defer monitorReadiness(p)()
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
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var reload <-chan time.Time
	for {
		select {
		case <-active.Done():
			return licenseStopError(active)
		case <-events:
			timer.Reset(300 * time.Millisecond)
			reload = timer.C
		case <-reload:
			reload = nil
			next, err := readConfig(filename)
			if err == nil && next.LicenseCode != cfg.LicenseCode {
				err = errors.New("changing LicenseCode requires restarting RelayNode")
			}
			if err == nil {
				nextIPs, resolveErr := resolvePanelIPs(active, next.Config, net.DefaultResolver.LookupNetIP)
				err = resolveErr
				if err == nil && slices.ContainsFunc(nextIPs, func(ip netip.Addr) bool { return !slices.Contains(panelIPs, ip) }) {
					err = errors.New("a new panel IP requires restarting RelayNode for authorization")
				}
			}
			if err == nil {
				err = p.Reload(next.Config)
			}
			if active.Err() != nil {
				return licenseStopError(active)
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

func licenseStopError(ctx context.Context) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, context.Canceled) {
		return nil
	}
	return fmt.Errorf("RelayNode authorization ended: %w", cause)
}

func Execute() error { api.RuntimeVersion = version; return rootCmd.Execute() }
