package controller

import (
	"errors"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestCertificateRotationDoesNotDelayRevocation(t *testing.T) {
	t.Setenv("XRAY_LOCATION_CONFIG", t.TempDir())
	c, manager := recoveryController(t)
	c.prepared = true
	c.config.DisableGetRule = true
	c.nodeInfo.EnableTLS = true
	c.nodeInfo.ConfigRevision = "current"
	c.appliedConfigRevision = "current"
	c.nodeInfo.Certificate = &api.CertificateReference{ID: 1, Revision: 1, ServerName: "node.example.test"}
	next := *c.nodeInfo
	next.ConfigRevision = "pending"
	next.Certificate = &api.CertificateReference{ID: 2, Revision: 1, ServerName: "node.example.test"}
	c.apiClient = &pendingCertificateAPI{node: &next}
	var waiting *api.CertificatePendingError
	if err := c.nodeInfoMonitor(); !errors.As(err, &waiting) {
		t.Fatalf("certificate rotation should remain pending: %v", err)
	}
	if len(manager.users) != 0 || len(*c.userList) != 0 {
		t.Fatal("pending certificate prevented revocation")
	}
	if c.appliedConfigRevision != "current" || c.nodeInfo.Certificate.ID != 1 || c.usersError != "" {
		t.Fatal("wrong applied state after pending rotation")
	}
}

func TestUnchangedCertificateSkipsRebuildButRetriesOlderCache(t *testing.T) {
	c, _ := recoveryController(t)
	c.config.DisableGetRule = true
	c.nodeInfo.EnableTLS = true
	c.nodeInfo.Certificate = &api.CertificateReference{ID: 1, Revision: 2, ServerName: "node.example.test"}
	status := &api.CertificateStatus{ID: 1, Revision: 2, Status: "applied"}
	c.plans = []handlerPlan{{certificate: status}}
	c.apiClient = &unchangedUserAPI{}
	if err := c.nodeInfoMonitor(); err != nil {
		t.Fatal("unchanged certificate was resolved again:", err)
	}
	if c.pendingCertificateStatus != nil {
		t.Fatal("unchanged certificate generated another receipt")
	}
	status.Revision = 1
	if c.certificateCurrent(c.nodeInfo) {
		t.Fatal("old cached certificate stopped update retries")
	}
}
