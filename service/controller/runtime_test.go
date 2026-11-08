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
