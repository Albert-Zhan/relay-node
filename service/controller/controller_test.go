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
	c.plan = &handlerPlan{certificate: status}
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

func TestCombinedCertificatePortFailureCannotRestoreRevokedUser(t *testing.T) {
	t.Setenv("XRAY_LOCATION_CONFIG", t.TempDir())
	c, manager := recoveryController(t)
	c.config.ListenIP = "127.0.0.1"
	c.config.DisableGetRule = true
	c.prepared = true
	c.nodeInfo.EnableTLS = true
	c.nodeInfo.Certificate = &api.CertificateReference{Source: "panel", ID: 1, Revision: 1, ServerName: "node.example.test"}
	next := *c.nodeInfo
	next.Port++
	next.Certificate = &api.CertificateReference{Source: "panel", ID: 2, ServerName: "node.example.test"}
	c.apiClient = &pendingCertificateAPI{node: &next}
	for range 3 {
		var waiting *api.CertificatePendingError
		if err := c.nodeInfoMonitor(); !errors.As(err, &waiting) {
			t.Fatal(err)
		}
		if len(manager.users) != 0 || len(*c.userList) != 0 || c.nodeInfo.Port == next.Port {
			t.Fatal("failed replacement restored credentials or moved listener")
		}
	}
}

type speedUpdate struct {
	fakeAPI
	node *api.NodeInfo
}

func (s *speedUpdate) GetNodeInfo() (*api.NodeInfo, error) { return s.node, nil }
func (*speedUpdate) GetUserList() (*[]api.UserInfo, error) {
	return nil, errors.New(api.UserNotModified)
}

func TestNodeLimitOnlyKeepsLiveBucket(t *testing.T) {
	c, m := recoveryController(t)
	c.config.DisableGetRule = true
	c.prepared = true
	key := c.buildUserTag(&(*c.userList)[0])
	buckets, release, err := c.dispatcher.Limiter.AcquireWithCancel(t.Context(), c.Tag, key, "192.0.2.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	before := m.users[key]
	next := *c.nodeInfo
	next.SpeedLimit, next.ConfigRevision = 62500000, "next"
	c.apiClient = &speedUpdate{node: &next}
	if err = c.nodeInfoMonitor(); err != nil {
		t.Fatal(err)
	}
	if m.users[key] != before || buckets[0].Limit() != 62500000 || c.appliedConfigRevision != "next" {
		t.Fatal("live node limit was not updated in place")
	}
}

func TestRejectedNodeStillAppliesFreshRevocations(t *testing.T) {
	c, m := recoveryController(t)
	next := *c.nodeInfo
	next.Port = 0
	c.apiClient = &pendingCertificateAPI{node: &next}
	if err := c.nodeInfoMonitor(); err == nil || len(m.users) != 0 || len(*c.userList) != 0 {
		t.Fatal("invalid replacement kept revoked account", err)
	}
}

func TestFailedCredentialRotationRetiresOldAccount(t *testing.T) {
	c, m := recoveryController(t)
	next := append([]api.UserInfo(nil), (*c.userList)...)
	next[0].UUID = "22222222-2222-4222-8222-222222222222"
	m.failAdds = 1
	if err := c.syncAuthorizedUsers(&next); err == nil || len(m.users) != 0 || len(*c.userList) != 0 {
		t.Fatal("failed rotation kept old account", err)
	}
}
