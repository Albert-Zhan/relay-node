package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Albert-Zhan/relay-node/panel"
	log "github.com/sirupsen/logrus"
)

// Only systemd-managed deployments opt in. A single writer publishes
// PID, ready listeners and desired listeners. No addresses or credentials.
func writeReadiness(dir string, pid, ready, expected int) error {
	f, err := os.CreateTemp(dir, ".ready-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintf(f, "%d %d %d\n", pid, ready, expected)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "ready"))
}

func monitorReadiness(p *panel.Panel) func() {
	dir := os.Getenv("RELAY_NODE_READY_DIR")
	if dir == "" {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		warned := false
		for {
			ready, expected := p.ListenerCounts()
			err := writeReadiness(dir, os.Getpid(), ready, expected)
			if err != nil && !warned {
				log.Warn("Cannot publish local listener readiness")
			}
			warned = err != nil
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { close(stop); <-done; os.Remove(filepath.Join(dir, "ready")) }
}
