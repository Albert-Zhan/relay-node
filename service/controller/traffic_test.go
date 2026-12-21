package controller

import (
	"context"
	"errors"
	"fmt"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	cstats "github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/features/stats"
)

type fakeAPI struct {
	report func(*[]api.UserTraffic) error
}

func (*fakeAPI) GetNodeInfo() (*api.NodeInfo, error)           { return nil, nil }
func (*fakeAPI) GetUserList() (*[]api.UserInfo, error)         { return nil, nil }
func (*fakeAPI) ReportNodeOnlineUsers(*[]api.OnlineUser) error { return nil }
func (f *fakeAPI) ReportTrafficBatch(_ string, b []api.UserTraffic) error {
	if f.report != nil {
		return f.report(&b)
	}
	return nil
}
func (*fakeAPI) Describe() api.ClientInfo                { return api.ClientInfo{} }
func (*fakeAPI) GetNodeRule() (*[]api.DetectRule, error) { return nil, errors.New(api.RuleNotModified) }
func (*fakeAPI) ReportIllegal(*[]api.DetectResult) error { return nil }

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
	users := []api.UserInfo{{UID: 1}}
	c := &Controller{stm: m, config: &Config{}, apiClient: client, userList: &users, Tag: "",
		trafficUsers: map[string]api.UserInfo{"tag": users[0]}, pending: make(map[int]api.UserTraffic)}
	q, err := trafficqueue.Open(t.TempDir(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })
	c.SetTrafficQueue(q)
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
	staged, e := c.trafficQueue.Peek(c.Identity())
	if e != nil || staged == nil {
		t.Fatal("missing durable batch", e)
	}
	if got := c.pending[1].Upload + staged.Rows[0].Upload; got != 125 {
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

func TestTrafficCollectionPreservesPanelLimits(t *testing.T) {
	c, _, _ := trafficController(t)
	c.Tag = "node"
	const nodeRate, planRate = 100 * 125000, 5 * 125000
	user := api.UserInfo{UID: 1, SpeedLimit: planRate}
	*c.userList = []api.UserInfo{user}
	tag := c.buildUserTag(&user)
	c.trafficUsers = map[string]api.UserInfo{tag: user}
	l := limiter.New()
	defer l.Close()
	c.dispatcher = &mydispatcher.DefaultDispatcher{Limiter: l}
	if err := l.AddInboundLimiter(c.Tag, nodeRate, c.userList, nil); err != nil {
		t.Fatal(err)
	}
	buckets, release, err := l.Acquire(t.Context(), c.Tag, tag, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	up, err := c.stm.RegisterCounter("user>>>" + tag + ">>>traffic>>>uplink")
	if err != nil {
		t.Fatal(err)
	}
	down, err := c.stm.RegisterCounter("user>>>" + tag + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		up.Add(375000)
		down.Add(125000)
		c.collectTraffic()
		if buckets[0].Limit() != nodeRate || buckets[1].Limit() != planRate {
			t.Fatalf("traffic collection changed node or plan rate: %v / %v", buckets[0].Limit(), buckets[1].Limit())
		}
	}
	if got := c.pending[user.UID]; got.Upload != 3*375000 || got.Download != 3*125000 {
		t.Fatalf("unexpected accumulated traffic: %+v", got)
	}
}

func BenchmarkCollectTraffic(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m, err := cstats.NewManager(context.Background(), &cstats.Config{})
			if err != nil {
				b.Fatal(err)
			}
			users := make([]api.UserInfo, n)
			c := &Controller{stm: m, userList: &users, trafficUsers: make(map[string]api.UserInfo, n)}
			for i := range users {
				users[i] = api.UserInfo{UID: i, UUID: fmt.Sprint(i)}
				c.trafficUsers[c.buildUserTag(&users[i])] = users[i]
			}
			c.collectTraffic()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				c.collectTraffic()
			}
		})
	}
}

func TestTrafficBatchLimitsAndPartialFailure(t *testing.T) {
	c, _, client := trafficController(t)
	for id := 1; id <= 5501; id++ {
		c.pending[id] = api.UserTraffic{UID: id, Upload: 1, Download: 2}
	}
	calls := 0
	client.report = func(batch *[]api.UserTraffic) error {
		calls++
		if len(*batch) > 500 {
			t.Fatal("oversized batch")
		}
		if calls == 2 {
			return errors.New("offline")
		}
		return nil
	}
	if c.flushTraffic() == nil {
		t.Fatal("failure hidden")
	}
	if stats, err := c.trafficQueue.Stats(c.Identity()); err != nil || stats.Bytes != 5001*3 || len(c.pending) != 0 {
		t.Fatalf("acknowledged rows replayed or failed rows lost: %d", len(c.pending))
	}
	var up, down int64
	client.report = func(batch *[]api.UserTraffic) error {
		for _, row := range *batch {
			up += row.Upload
			down += row.Download
		}
		return nil
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if up != 5001 || down != 10002 || len(c.pending) != 0 {
		t.Fatal(up, down, c.pending)
	}
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 3*(1<<40) + 7, Download: 2*(1<<40) + 11}
	up, down = 0, 0
	calls = 0
	client.report = func(batch *[]api.UserTraffic) error {
		calls++
		var u, d int64
		for _, row := range *batch {
			u += row.Upload
			d += row.Download
		}
		if u > 1<<40 || d > 1<<40 {
			t.Fatal("byte cap exceeded")
		}
		up += u
		down += d
		return nil
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if up != 3*(1<<40)+7 || down != 2*(1<<40)+11 || calls != 4 {
		t.Fatal(up, down, calls)
	}
}

func TestTrafficSnapshotRetainsArrivalsDuringReporting(t *testing.T) {
	c, _, client := trafficController(t)
	const original = 3*(1<<40) + 7
	c.pending[1] = api.UserTraffic{UID: 1, Upload: original, Download: 11}
	var sent int64
	client.report = func(batch *[]api.UserTraffic) error {
		if sent == 0 {
			c.mu.Lock()
			row := c.pending[1]
			row.UID = 1
			row.Upload += 5
			c.pending[1] = row
			c.pending[2] = api.UserTraffic{UID: 2, Upload: 9}
			c.mu.Unlock()
		}
		for _, row := range *batch {
			sent += row.Upload
		}
		return nil
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if sent != original || c.pending[1].Upload != 5 || c.pending[1].Download != 0 || c.pending[2].Upload != 9 {
		t.Fatal("new traffic mixed into the immutable snapshot", sent, c.pending)
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if sent != original+14 || len(c.pending) != 0 {
		t.Fatal("new traffic lost", sent, c.pending)
	}
}

func BenchmarkTrafficFlushSQLite(b *testing.B) {
	for _, n := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			q, err := trafficqueue.Open(b.TempDir(), 64<<20)
			if err != nil {
				b.Fatal(err)
			}
			defer q.Close()
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				c := &Controller{trafficQueue: q, config: &Config{}, pending: make(map[int]api.UserTraffic, n), apiClient: &fakeAPI{report: func(*[]api.UserTraffic) error { return nil }}}
				for j := 1; j <= n; j++ {
					c.pending[j] = api.UserTraffic{UID: j, Upload: 1, Download: 1}
				}
				if err := c.flushTraffic(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

type unchangedUserAPI struct{ fakeAPI }

func (*unchangedUserAPI) GetNodeInfo() (*api.NodeInfo, error) {
	return nil, errors.New(api.NodeNotModified)
}
func (*unchangedUserAPI) GetUserList() (*[]api.UserInfo, error) {
	return nil, errors.New(api.UserNotModified)
}

func BenchmarkUserNotModified(b *testing.B) {
	for _, n := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			users := make([]api.UserInfo, n)
			for i := range users {
				users[i] = api.UserInfo{UID: i + 1}
			}
			c := &Controller{config: &Config{}, apiClient: &unchangedUserAPI{}, nodeInfo: &api.NodeInfo{Port: 443}, userList: &users}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := c.nodeInfoMonitor(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func (c *Controller) flushTraffic() error { return c.flushTrafficContext(context.Background()) }

type retryTrafficClient struct {
	*fakeAPI
	ids     []string
	amounts []int64
}

func (f *retryTrafficClient) ReportTrafficBatch(id string, rows []api.UserTraffic) error {
	f.ids = append(f.ids, id)
	f.amounts = append(f.amounts, rows[0].Upload)
	if len(f.ids) == 1 {
		return errors.New("lost reply")
	}
	return nil
}

func TestSQLiteBatchRetryKeepsIDAndSeparatesNewCounters(t *testing.T) {
	c, _, f := trafficController(t)
	retry := &retryTrafficClient{fakeAPI: f}
	c.apiClient = retry
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 25}
	if c.flushTraffic() == nil {
		t.Fatal("expected failure")
	}
	c.AdoptTraffic([]api.UserTraffic{{UID: 1, Upload: 4}})
	if err := c.flushTraffic(); err != nil || len(c.pending) != 0 {
		t.Fatal(c.pending, err)
	}
	if len(retry.ids) != 3 || retry.ids[0] == "" || retry.ids[0] != retry.ids[1] || retry.ids[1] == retry.ids[2] || retry.amounts[0] != 25 || retry.amounts[1] != 25 || retry.amounts[2] != 4 {
		t.Fatal(retry.ids, retry.amounts)
	}
}
