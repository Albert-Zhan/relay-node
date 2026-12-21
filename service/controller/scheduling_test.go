package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
	log "github.com/sirupsen/logrus"
)

type syncingAPI struct {
	*fakeAPI
	node  *api.NodeInfo
	users *[]api.UserInfo
}

func (f *syncingAPI) GetNodeInfo() (*api.NodeInfo, error)   { return f.node, nil }
func (f *syncingAPI) GetUserList() (*[]api.UserInfo, error) { return f.users, nil }
func (*syncingAPI) FetchedUsersRevision() string            { return "desired-users" }

func TestSlowReportDoesNotBlockUserSyncOrAuditPersistence(t *testing.T) {
	c, _ := recoveryController(t)
	c.logger = log.NewEntry(log.New())
	c.prepared = true
	q, err := trafficqueue.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c.SetTrafficQueue(q)
	c.nodeInfo.TrafficVersion = 1
	users := []api.UserInfo{}
	syncAPI := &syncingAPI{fakeAPI: &fakeAPI{}, node: c.nodeInfo, users: &users}
	entered, release := make(chan struct{}), make(chan struct{})
	c.apiClient = &managedSyncAPI{syncingAPI: syncAPI, batch: func(string, []api.UserTraffic) error {
		close(entered)
		<-release
		return errors.New("ambiguous response")
	}}
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 100}
	done := make(chan error, 1)
	go func() { done <- c.flushTraffic() }()
	<-entered
	synced := make(chan error, 1)
	go func() {
		if err := c.nodeInfoMonitor(); err != nil {
			synced <- err
			return
		}
		c.mu.Lock()
		c.pendingDetect = map[api.DetectResult]bool{{EventID: "12345678-1234-4321-8123-123456789abc", UID: 1, RuleID: 1, Count: 1, Action: "block", Destination: "tcp:example.com:443", FirstSeen: time.Now().Unix(), LastSeen: time.Now().Unix()}: true}
		err := c.persistAudit()
		c.mu.Unlock()
		synced <- err
	}()
	select {
	case err := <-synced:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Error("slow report blocked configuration or persistence")
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("ambiguous report must remain queued")
	}
	if len(*c.userList) != 0 || c.appliedUsersRevision != "desired-users" {
		t.Fatal("user removal not applied while reporting")
	}
	stats, err := q.Stats(c.Identity())
	if err != nil || stats.Batches != 1 {
		t.Fatal("unacknowledged traffic lost", stats, err)
	}
}

type managedSyncAPI struct {
	*syncingAPI
	batch func(string, []api.UserTraffic) error
}

func (f *managedSyncAPI) ReportTrafficBatch(id string, rows []api.UserTraffic) error {
	return f.batch(id, rows)
}

func TestExpiredReportBudgetKeepsDurableBatch(t *testing.T) {
	c, _, _ := trafficController(t)
	q, err := trafficqueue.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c.SetTrafficQueue(q)
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 123}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = c.flushTrafficContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	stats, err := q.Stats(c.Identity())
	if err != nil || stats.Bytes != 123 {
		t.Fatal("expired request lost staged traffic", stats, err)
	}
}

func TestFailedUserApplicationKeepsPreviousAcknowledgement(t *testing.T) {
	c, m := recoveryController(t)
	c.prepared = true
	c.logger = log.NewEntry(log.New())
	c.appliedUsersRevision = "old-applied"
	next := append([]api.UserInfo(nil), (*c.userList)...)
	next[0].UUID = "22222222-2222-4222-8222-222222222222"
	c.apiClient = &syncingAPI{fakeAPI: &fakeAPI{}, node: c.nodeInfo, users: &next}
	m.failAdds = 1
	if err := c.nodeInfoMonitor(); err == nil {
		t.Fatal("injected core application failure ignored")
	}
	if c.appliedUsersRevision != "old-applied" || c.usersError != "users_apply_failed" {
		t.Fatal("fetch acknowledged before successful apply")
	}
	if err := c.nodeInfoMonitor(); err != nil {
		t.Fatal(err)
	}
	if c.appliedUsersRevision != "desired-users" || c.usersError != "" {
		t.Fatal("successful retry not acknowledged")
	}
}

func TestWaitingForRoutingReportsTrafficWithoutOnlineDevices(t *testing.T) {
	c, counter, client := trafficController(t)
	c.waitingRouting = true
	c.dispatcher = &mydispatcher.DefaultDispatcher{Limiter: limiter.New()}
	counter.Add(87)
	var sent int64
	client.report = func(batch *[]api.UserTraffic) error { sent += (*batch)[0].Upload; return nil }
	if err := c.userInfoMonitorContext(t.Context()); err != nil || sent != 87 {
		t.Fatalf("pending routing should only skip online devices, sent=%d error=%v", sent, err)
	}
}

type scopedAPI struct {
	fakeAPI
	nodes, users, rules int
}

func (f *scopedAPI) GetNodeInfo() (*api.NodeInfo, error) {
	f.nodes++
	return nil, errors.New(api.NodeNotModified)
}
func (f *scopedAPI) GetUserList() (*[]api.UserInfo, error) {
	f.users++
	return nil, errors.New(api.UserNotModified)
}
func (f *scopedAPI) GetNodeRule() (*[]api.DetectRule, error) {
	f.rules++
	return nil, errors.New(api.RuleNotModified)
}
func TestResourceRefreshWithUnchangedRevisions(t *testing.T) {
	c, _ := recoveryController(t)
	f := new(scopedAPI)
	c.apiClient = f
	c.prepared = true
	if err := c.syncResource("users"); err != nil || f.users != 1 || f.nodes != 0 || f.rules != 0 {
		t.Fatal("user refresh", err)
	}
	if err := c.syncResource("rules"); err != nil || f.users != 1 || f.nodes != 0 || f.rules != 1 {
		t.Fatal("rule refresh", err)
	}
	c.syncError = "previous failure"
	if err := c.syncResource("users"); err != nil || f.nodes != 1 || f.users != 2 || f.rules != 2 {
		t.Fatal("failed sync must reconcile all resources", err)
	}
}
