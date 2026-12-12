package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/managedcert"
	"github.com/Albert-Zhan/relay-node/common/mylego"
)

func (c *Controller) certificateConfig(node *api.NodeInfo, locked bool) (*Config, *api.CertificateStatus, error) {
	if node.Certificate == nil {
		return c.config, nil, nil
	}
	client, ok := c.apiClient.(api.CertificateClient)
	if !ok {
		return nil, nil, errors.New("panel certificate extension requires an updated API client")
	}
	root := os.Getenv("XRAY_LOCATION_CONFIG")
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return nil, nil, err
		}
	}
	host := sha256.Sum256([]byte(c.clientInfo.APIHost))
	directory := filepath.Join(root, "cert", "managed", hex.EncodeToString(host[:8]), strconv.Itoa(c.clientInfo.NodeID))
	resolve := func() (managedcert.Material, error) { return managedcert.Resolve(directory, node.Certificate, client) }
	var material managedcert.Material
	var err error
	if locked {
		material, err = withoutStateLock(c, resolve)
	} else {
		material, err = resolve()
	}
	if err != nil {
		state := "failed"
		if node.Certificate.Revision == 0 {
			state = "waiting"
		}
		c.pendingCertificateStatus = &api.CertificateStatus{ID: node.Certificate.ID, Status: state}
		var pending *api.CertificatePendingError
		if errors.As(err, &pending) {
			return nil, nil, err
		}
		return nil, nil, &api.CertificatePendingError{Reason: err.Error()}
	}
	if material.Warning != "" {
		c.logger.WithField("reason", material.Warning).Warn("Managed certificate update failed; retaining the previous valid version")
	}
	copy := *c.config
	copy.CertConfig = &mylego.CertConfig{CertMode: "file", CertFile: material.CertFile, KeyFile: material.KeyFile}
	if c.config.CertConfig != nil {
		copy.CertConfig.RejectUnknownSni = c.config.CertConfig.RejectUnknownSni
	}
	return &copy, &material.Status, nil
}

// Avoid rebuilding an unchanged managed TLS listener on each poll. A cached
// older generation must still retry, even when the panel replies 304.
func (c *Controller) certificateCurrent(next *api.NodeInfo) bool {
	if next.Certificate == nil || next.Certificate.Revision == 0 || len(c.plans) == 0 {
		return false
	}
	applied := c.plans[0].certificate
	return applied != nil && applied.ID == next.Certificate.ID &&
		applied.Revision == next.Certificate.Revision && reflect.DeepEqual(c.nodeInfo, next)
}

func certificateOnlyChange(old, next *api.NodeInfo) bool {
	if old == nil || next == nil || old.Certificate == nil && next.Certificate == nil {
		return false
	}
	a, b := *old, *next
	a.Certificate = nil
	b.Certificate = nil
	// The panel's config digest can change along with the binding.
	a.ConfigRevision, b.ConfigRevision = "", ""
	return reflect.DeepEqual(a, b)
}
func (c *Controller) flushCertificateStatus(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pending := c.pendingCertificateStatus
	if pending == nil {
		return
	}
	status := *pending
	if client, ok := c.requestClient(ctx).(api.CertificateClient); ok {
		if sendWithoutStateLock(c, func() error { return client.ReportCertificateStatus(status) }) == nil && c.pendingCertificateStatus == pending {
			c.pendingCertificateStatus = nil
		}
	}
}
