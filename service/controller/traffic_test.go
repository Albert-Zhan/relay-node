package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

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

func TestAutoLimitUsesActualSamplingWindow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		bytes   int64
		limited bool
	}{
		{"delayed_poll", 10 * time.Second, 250000, false},
		{"early_collection", 100 * time.Millisecond, 25000, true},
		{"normal_poll", time.Second, 250000, true},
		{"no_baseline", 0, 250000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _ := trafficController(t)
			c.config.UpdatePeriodic = 1
			c.config.AutoSpeedLimitConfig = &AutoSpeedLimitConfig{Limit: 1, LimitSpeed: 1, LimitDuration: 1}
			c.limitedUsers = make(map[api.UserInfo]LimitInfo)
			c.warnedUsers = make(map[api.UserInfo]int)
			l := limiter.New()
			defer l.Close()
			c.dispatcher = &mydispatcher.DefaultDispatcher{Limiter: l}
			if err := l.AddInboundLimiter(c.Tag, 0, c.userList, nil); err != nil {
				t.Fatal(err)
			}
			user := (*c.userList)[0]
			tag := c.buildUserTag(&user)
			c.trafficUsers = map[string]api.UserInfo{tag: user}
			counter, err := c.stm.RegisterCounter("user>>>" + tag + ">>>traffic>>>uplink")
			if err != nil {
				t.Fatal(err)
			}
			counter.Add(tc.bytes)
			now := time.Unix(1000, 0)
			if tc.elapsed > 0 {
				c.trafficSample = now.Add(-tc.elapsed)
			}
			c.collectTrafficAt(now)
			_, limited := c.limitedUsers[user]
			if limited != tc.limited {
				t.Fatalf("limited=%v, want %v", limited, tc.limited)
			}
			if c.pending[user.UID].Upload != tc.bytes {
				t.Fatal("sampling change lost reportable traffic")
			}
			if limited {
				c.collectTrafficAt(now.Add(time.Minute))
				if len(c.limitedUsers) != 0 {
					t.Fatal("expired limit was not restored")
				}
			}
		})
	}
}

func TestAutoLimitSkipsRemovedOrReplacedUsers(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run(fmt.Sprintf("removed_%v", removed), func(t *testing.T) {
			c, _, _ := trafficController(t)
			old := (*c.userList)[0]
			tag := c.buildUserTag(&old)
			c.trafficUsers = map[string]api.UserInfo{tag: old}
			c.collectTrafficAt(time.Unix(999, 0)) // Warm the index before replacing credentials.
			c.config.AutoSpeedLimitConfig = &AutoSpeedLimitConfig{Limit: 1}
			c.limitedUsers = map[api.UserInfo]LimitInfo{old: {end: 1}}
			c.warnedUsers = map[api.UserInfo]int{old: 1}
			if removed {
				*c.userList = nil
			} else {
				(*c.userList)[0].UUID = "new-credential"
			}
			c.trafficSample = time.Unix(1000, 0)
			// No dispatcher: attempting to restore the obsolete user would panic.
			c.collectTrafficAt(c.trafficSample.Add(time.Second))
			if len(c.limitedUsers) != 1 {
				t.Fatal("obsolete user limit was modified")
			}
		})
	}
}

func BenchmarkCollectTrafficAutoLimit(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m, err := cstats.NewManager(context.Background(), &cstats.Config{})
			if err != nil {
				b.Fatal(err)
			}
			users := make([]api.UserInfo, n)
			c := &Controller{stm: m, userList: &users, trafficUsers: make(map[string]api.UserInfo, n),
				config:       &Config{AutoSpeedLimitConfig: &AutoSpeedLimitConfig{Limit: 1}},
				limitedUsers: make(map[api.UserInfo]LimitInfo), warnedUsers: make(map[api.UserInfo]int)}
			for i := range users {
				users[i] = api.UserInfo{UID: i, Email: fmt.Sprint(i)}
				c.trafficUsers[c.buildUserTag(&users[i])] = users[i]
			}
			now := time.Unix(1000, 0)
			c.trafficSample = now
			c.collectTrafficAt(now)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				now = now.Add(time.Second)
				c.collectTrafficAt(now)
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
	if len(c.pending) != 5001 {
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

func BenchmarkTrafficFlushMemory(b *testing.B) {
	for _, n := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				c := &Controller{config: &Config{}, pending: make(map[int]api.UserTraffic, n), apiClient: &fakeAPI{report: func(*[]api.UserTraffic) error { return nil }}}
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
			c := &Controller{config: &Config{DisableGetRule: true}, apiClient: &unchangedUserAPI{}, nodeInfo: &api.NodeInfo{Port: 443}, userList: &users}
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
