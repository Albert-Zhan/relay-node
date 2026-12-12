package controller

import (
	"context"
	"sort"
	"strings"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
)

type trafficCounterNames struct {
	inbound, uplink, downlink string
}

// Retain pointers to the current snapshot instead of hashing every credential
// on each sample. Check positions so replacement slices and reordered users
// also rebuild the index, including callers that reuse the slice pointer.
func (c *Controller) refreshTrafficIndex() {
	users := *c.userList
	valid := c.trafficIndexSource == c.userList && len(c.trafficIndex) == len(users)
	if valid {
		for i := range users {
			if c.trafficIndex[users[i].UID] != &users[i] {
				valid = false
				break
			}
		}
	}
	if valid {
		return
	}
	c.trafficIndex = make(map[int]*api.UserInfo, len(users))
	for i := range users {
		c.trafficIndex[users[i].UID] = &users[i]
	}
	c.trafficIndexSource = c.userList
}

// collectTraffic drains counters atomically into an in-memory pending queue.
// New bytes go to the next interval while an HTTP report is in flight.
func (c *Controller) collectTraffic() {
	c.refreshTrafficIndex()
	if c.trafficCounters == nil {
		c.trafficCounters = make(map[string]trafficCounterNames, len(c.trafficUsers))
	}
	for tag, user := range c.trafficUsers {
		names, cached := c.trafficCounters[tag]
		if !cached {
			names.inbound, _, _ = strings.Cut(tag, "|")
			names.uplink, names.downlink = "user>>>"+tag+">>>traffic>>>uplink", "user>>>"+tag+">>>traffic>>>downlink"
			c.trafficCounters[tag] = names
		}
		var up, down int64
		if counter := c.stm.GetCounter(names.uplink); counter != nil {
			up = counter.Set(0)
		}
		if counter := c.stm.GetCounter(names.downlink); counter != nil {
			down = counter.Set(0)
		}
		actual := c.trafficIndex[user.UID]
		exists := actual != nil && names.inbound == c.Tag && sameUserCredentials(*actual, user)
		if !exists && c.dispatcher != nil {
			if !c.dispatcher.Limiter.HasActiveUser(names.inbound, tag) {
				c.stm.UnregisterCounter(names.uplink)
				c.stm.UnregisterCounter(names.downlink)
				delete(c.trafficUsers, tag)
				delete(c.trafficCounters, tag)
			}
		}
		if up == 0 && down == 0 {
			continue
		}
		value := c.pending[user.UID]
		value.UID = user.UID
		value.Upload += up
		value.Download += down
		c.pending[user.UID] = value
	}
}

func (c *Controller) flushTrafficContext(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	client := c.requestClient(ctx)
	if c.trafficQueue != nil {
		return c.flushDurableTraffic(ctx, client)
	}
	if len(c.pending) == 0 {
		return nil
	}
	if c.config.DisableUploadTraffic {
		clear(c.pending)
		return nil
	}
	snapshot := c.pendingTraffic()
	for len(snapshot) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, err := trafficChunk(snapshot)
		if err != nil {
			return err
		}
		if err := sendWithoutStateLock(c, func() error { return client.ReportUserTraffic(&batch) }); err != nil {
			return err
		}
		snapshot = c.consumeTraffic(snapshot, batch)
	}
	return nil
}

func (c *Controller) pendingTraffic() []api.UserTraffic {
	result := make([]api.UserTraffic, 0, len(c.pending))
	for _, value := range c.pending {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UID < result[j].UID })
	return result
}

func (c *Controller) PendingTraffic() []api.UserTraffic {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pendingTraffic()
}

func (c *Controller) AdoptTraffic(batch []api.UserTraffic) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, value := range batch {
		old := c.pending[value.UID]
		old.UID = value.UID
		old.Upload += value.Upload
		old.Download += value.Download
		c.pending[value.UID] = old
	}
}

func (c *Controller) Identity() string {
	return trafficqueue.Identity(c.clientInfo.APIHost, c.clientInfo.NodeID)
}
