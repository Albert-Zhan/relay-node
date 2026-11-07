package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	cstats "github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/features/stats"
)

type fakeAPI struct {
	report func(*[]api.UserTraffic) error
}

func (*fakeAPI) GetNodeInfo() (*api.NodeInfo, error)           { return nil, nil }
func (*fakeAPI) GetUserList() (*[]api.UserInfo, error)         { return nil, nil }
func (*fakeAPI) ReportNodeStatus(*api.NodeStatus) error        { return nil }
func (*fakeAPI) ReportNodeOnlineUsers(*[]api.OnlineUser) error { return nil }
func (f *fakeAPI) ReportUserTraffic(b *[]api.UserTraffic) error {
	if f.report != nil {
		return f.report(b)
	}
	return nil
}
func (*fakeAPI) Describe() api.ClientInfo                { return api.ClientInfo{} }
func (*fakeAPI) GetNodeRule() (*[]api.DetectRule, error) { return nil, nil }
func (*fakeAPI) ReportIllegal(*[]api.DetectResult) error { return nil }
func (*fakeAPI) Debug()                                  {}

func trafficController(t *testing.T) (*Controller, stats.Counter, *fakeAPI) {
	t.Helper()
	m, err := cstats.NewManager(context.Background(), &cstats.Config{})
	if err != nil {
		t.Fatal(err)
	}
	counter, err := m.RegisterCounter("user>>>tag>>>traffic>>>uplink")
	if err != nil {
		t.Fatal(err)
	}
	client := new(fakeAPI)
	users := []api.UserInfo{{UID: 1, Email: "user"}}
	c := &Controller{stm: m, config: &Config{}, apiClient: client, userList: &users, Tag: "",
		trafficUsers: map[string]api.UserInfo{"tag": users[0]}, pending: make(map[int]api.UserTraffic)}
	return c, counter, client
}

func TestTrafficArrivingDuringReportIsRetained(t *testing.T) {
	c, counter, client := trafficController(t)
	counter.Add(100)
	c.collectTraffic()
	client.report = func(batch *[]api.UserTraffic) error {
		if len(*batch) != 1 || (*batch)[0].Upload != 100 {
			t.Fatal(*batch)
		}
		counter.Add(25)
		return nil
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	c.collectTraffic()
	if got := c.pending[1].Upload; got != 25 {
		t.Fatalf("next interval has %d bytes, want 25", got)
	}
}

func TestFailedReportsAndRemovedUsersRetainTraffic(t *testing.T) {
	c, counter, client := trafficController(t)
	counter.Add(100)
	c.collectTraffic()
	client.report = func(*[]api.UserTraffic) error { return errors.New("panel offline") }
	if err := c.flushTraffic(); err == nil {
		t.Fatal("report failure ignored")
	}
	empty := []api.UserInfo{}
	c.userList = &empty
	counter.Add(25)
	c.collectTraffic()
	if got := c.pending[1].Upload; got != 125 {
		t.Fatalf("pending %d, want 125", got)
	}
	client.report = nil
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if len(c.pending) != 0 {
		t.Fatal("successful report remained pending")
	}
}
