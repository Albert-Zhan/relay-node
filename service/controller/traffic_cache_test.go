package controller

import (
	"context"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/limiter"
)

func TestTrafficCacheFollowsCounterAndNodeLifecycle(t *testing.T) {
	c, _, _ := trafficController(t)
	c.Tag = "old-node"
	user := (*c.userList)[0]
	oldTag := c.buildUserTag(&user)
	c.trafficUsers = map[string]api.UserInfo{oldTag: user}
	c.collectTraffic() // No counter exists yet.
	name := "user>>>" + oldTag + ">>>traffic>>>uplink"
	first, err := c.stm.RegisterCounter(name)
	if err != nil {
		t.Fatal(err)
	}
	first.Add(17)
	c.collectTraffic()
	c.stm.UnregisterCounter(name)
	second, err := c.stm.RegisterCounter(name)
	if err != nil {
		t.Fatal(err)
	}
	second.Add(23)
	c.collectTraffic()
	if c.pending[user.UID].Upload != 40 {
		t.Fatal("late or replaced counter was missed", c.pending)
	}

	l := limiter.New()
	defer l.Close()
	c.dispatcher = &mydispatcher.DefaultDispatcher{Limiter: l}
	if err := l.AddInboundLimiter(c.Tag, 0, c.userList, nil); err != nil {
		t.Fatal(err)
	}
	_, release, err := l.Acquire(context.Background(), c.Tag, oldTag, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	c.Tag = "new-node"
	newTag := c.buildUserTag(&user)
	c.trafficUsers[newTag] = user
	current, err := c.stm.RegisterCounter("user>>>" + newTag + ">>>traffic>>>uplink")
	if err != nil {
		t.Fatal(err)
	}
	second.Add(5)
	current.Add(7)
	c.collectTraffic()
	if c.pending[user.UID].Upload != 52 {
		t.Fatal("old generation lost its final bytes", c.pending)
	}
	if _, ok := c.trafficUsers[oldTag]; !ok {
		t.Fatal("active generation retired early")
	}
	release()
	c.collectTraffic()
	if _, ok := c.trafficUsers[oldTag]; ok {
		t.Fatal("inactive old generation retained")
	}
	if _, ok := c.trafficCounters[oldTag]; ok {
		t.Fatal("retired counter names retained")
	}
	if c.stm.GetCounter(name) != nil {
		t.Fatal("retired core counter retained")
	}
}

func TestTrafficIndexFollowsReusedAndReorderedSlices(t *testing.T) {
	c, _, _ := trafficController(t)
	users := []api.UserInfo{{UID: 1}, {UID: 2}}
	c.userList = &users
	c.collectTraffic()
	users[0], users[1] = users[1], users[0]
	c.collectTraffic()
	if c.trafficIndex[1] != &users[1] || c.trafficIndex[2] != &users[0] {
		t.Fatal("reordered slice retained stale positions")
	}
	users = []api.UserInfo{{UID: 3}, {UID: 4}}
	c.collectTraffic()
	if c.trafficIndex[1] != nil || c.trafficIndex[3] != &users[0] {
		t.Fatal("replacement backing array retained old users")
	}
	users = nil
	c.collectTraffic()
	if len(c.trafficIndex) != 0 {
		t.Fatal("revoked snapshot retained an index")
	}
}
