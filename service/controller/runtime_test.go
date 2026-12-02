package controller

import (
	"context"
	"encoding/json/v2"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

type runtimeCapture struct {
	*fakeAPI
	status api.RuntimeStatus
}

func (f *runtimeCapture) ReportRuntime(s api.RuntimeStatus) error { f.status = s; return nil }
func (*runtimeCapture) FetchedRulesRevision() string              { return "" }
func TestUserRuntimeFieldsRequirePanelCapability(t *testing.T) {
	c, _, client := trafficController(t)
	capture := &runtimeCapture{fakeAPI: client}
	c.apiClient = capture
	c.nodeInfo = &api.NodeInfo{StatusVersion: 1}
	c.appliedUsersRevision = "revision"
	c.usersError = "users_apply_failed"
	for _, version := range []int{0, 1} {
		c.nodeInfo.UsersStatusVersion = version
		c.reportRuntimeContext(context.Background())
		raw, err := json.Marshal(capture.status)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		json.Unmarshal(raw, &fields)
		_, present := fields["applied_users_revision"]
		if present != (version == 1) {
			t.Fatal("unnegotiated fields broke old panel compatibility", string(raw))
		}
	}
}

func TestTunnelListenerAcknowledgementRequiresReadyInbound(t *testing.T) {
	c, _, client := trafficController(t)
	capture := &runtimeCapture{fakeAPI: client}
	c.apiClient = capture
	c.nodeInfo = &api.NodeInfo{StatusVersion: 1, ListenIP: "10.200.0.2"}
	c.running, c.plans = true, []handlerPlan{{}}
	for _, dirty := range []bool{true, false, true} {
		c.nodeDirty = dirty
		c.reportRuntimeContext(context.Background())
		if dirty && (capture.status.ListenIPVersion != 0 || capture.status.ListenIP != "") {
			t.Fatal("unready listener was acknowledged", capture.status)
		}
		if !dirty && (capture.status.ListenIPVersion != 1 || capture.status.ListenIP != "10.200.0.2") {
			t.Fatal("ready listener was not acknowledged", capture.status)
		}
	}
}
