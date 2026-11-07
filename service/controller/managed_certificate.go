package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/managedcert"
	"github.com/XrayR-project/XrayR/common/mylego"
)

func (c *Controller) certificateConfig(node *api.NodeInfo) (*Config, *api.CertificateStatus, error) {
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
	material, err := managedcert.Resolve(directory, node.Certificate, client)
	if err != nil {
		state := "failed"
		if node.Certificate.Revision == 0 {
			state = "waiting"
		}
		c.pendingCertificateStatus = &api.CertificateStatus{ID: node.Certificate.ID, Status: state}
		c.flushCertificateStatus()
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
func certificateOnlyChange(old, next *api.NodeInfo) bool {
	if old == nil || next == nil || old.Certificate == nil && next.Certificate == nil {
		return false
	}
	a, b := *old, *next
	a.Certificate = nil
	b.Certificate = nil
	return reflect.DeepEqual(a, b)
}
func (c *Controller) flushCertificateStatus() {
	if c.pendingCertificateStatus == nil {
		return
	}
	if client, ok := c.apiClient.(api.CertificateClient); ok {
		if client.ReportCertificateStatus(*c.pendingCertificateStatus) == nil {
			c.pendingCertificateStatus = nil
		}
	}
}
