package controller

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/mylego"
	log "github.com/sirupsen/logrus"
)

type pendingCertificateAPI struct {
	fakeAPI
	node   *api.NodeInfo
	states []api.CertificateStatus
}

func (c *pendingCertificateAPI) GetNodeInfo() (*api.NodeInfo, error) { return c.node, nil }
func (*pendingCertificateAPI) GetUserList() (*[]api.UserInfo, error) {
	users := []api.UserInfo{}
	return &users, nil
}
func (*pendingCertificateAPI) GetCertificate(*api.CertificateReference) (*api.CertificateBundle, error) {
	return nil, &api.CertificatePendingError{}
}
func (c *pendingCertificateAPI) ReportCertificateStatus(status api.CertificateStatus) error {
	c.states = append(c.states, status)
	return nil
}
func TestPendingManagedCertificatePreparesWithoutListener(t *testing.T) {
	t.Setenv("XRAY_LOCATION_CONFIG", t.TempDir())
	client := &pendingCertificateAPI{node: &api.NodeInfo{NodeID: 1, NodeType: "Vless", EnableTLS: true, TransportProtocol: "tcp", Port: 443, Certificate: &api.CertificateReference{Source: "panel", ID: 1, Revision: 0, ServerName: "node.example.test"}}}
	cfg := &Config{ListenIP: "127.0.0.1", UpdatePeriodic: 1, DisableGetRule: true, CertConfig: &mylego.CertConfig{CertMode: "file", CertFile: filepath.Join(t.TempDir(), "missing.pem"), KeyFile: "missing.key"}}
	makeController := func() *Controller {
		return &Controller{apiClient: client, config: cfg, logger: log.NewEntry(log.New()), clientInfo: api.ClientInfo{NodeID: 1, APIHost: "https://panel.example.test"}}
	}
	c := makeController()
	if err := c.Prepare(); err != nil {
		t.Fatal(err)
	}
	defer c.cancel()
	if !c.prepared || !c.suspended || !c.waitingCertificate || len(c.plans) != 0 {
		t.Fatal("pending node opened or failed preparation")
	}
	if c.pendingCertificateStatus == nil || len(client.states) != 0 {
		t.Fatal("prepare must stage status without network reporting")
	}
	c.flushCertificateStatus(context.Background())
	if len(client.states) != 1 || client.states[0].Status != "waiting" {
		t.Fatal("pending not reported")
	}
	snapshot := c.Snapshot()
	if !snapshot.waitingCertificate {
		t.Fatal("waiting state lost in rollback")
	}
	client.node.Certificate = nil
	local := makeController()
	err := local.Prepare()
	defer local.cancel()
	var pending *api.CertificatePendingError
	if err == nil || errors.As(err, &pending) {
		t.Fatal("missing extension must retain local file requirement", err)
	}
}
