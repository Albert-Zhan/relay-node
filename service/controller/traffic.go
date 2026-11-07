package controller

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/XrayR-project/XrayR/api"
)

// collectTraffic drains counters atomically into an in-memory pending queue.
// New bytes go to the next interval while an HTTP report is in flight.
func (c *Controller) collectTraffic() {
	current := make(map[string]bool)
	for _, user := range *c.userList {
		current[c.buildUserTag(&user)] = true
	}
	for tag, user := range c.trafficUsers {
		var up, down int64
		if counter := c.stm.GetCounter("user>>>" + tag + ">>>traffic>>>uplink"); counter != nil {
			up = counter.Set(0)
		}
		if counter := c.stm.GetCounter("user>>>" + tag + ">>>traffic>>>downlink"); counter != nil {
			down = counter.Set(0)
		}
		c.updateAutoLimit(user, up, down)
		if !current[tag] && c.dispatcher != nil {
			inbound, _, _ := strings.Cut(tag, "|")
			if !c.dispatcher.Limiter.HasActiveUser(inbound, tag) {
				c.stm.UnregisterCounter("user>>>" + tag + ">>>traffic>>>uplink")
				c.stm.UnregisterCounter("user>>>" + tag + ">>>traffic>>>downlink")
				delete(c.trafficUsers, tag)
			}
		}
		if up == 0 && down == 0 {
			continue
		}
		value := c.pending[user.UID]
		value.UID, value.Email = user.UID, user.Email
		value.Upload += up
		value.Download += down
		c.pending[user.UID] = value
	}
}

func (c *Controller) flushTraffic() error {
	if len(c.pending) == 0 {
		return nil
	}
	if c.config.DisableUploadTraffic {
		clear(c.pending)
		return nil
	}
	batch := c.pendingTraffic()
	if err := c.apiClient.ReportUserTraffic(&batch); err != nil {
		return err
	}
	clear(c.pending)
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
		old.UID, old.Email = value.UID, value.Email
		old.Upload += value.Upload
		old.Download += value.Download
		c.pending[value.UID] = old
	}
}

func (c *Controller) Identity() string {
	return c.clientInfo.APIHost + "|" + c.clientInfo.NodeType + "|" + fmt.Sprint(c.clientInfo.NodeID)
}

func (c *Controller) updateAutoLimit(user api.UserInfo, up, down int64) {
	cfg := c.config.AutoSpeedLimitConfig
	if cfg == nil || cfg.Limit <= 0 {
		return
	}
	// Removed users may still have bytes to report, but must not be restored by
	// the automatic speed limiter.
	current := false
	for _, u := range *c.userList {
		if u == user {
			current = true
			break
		}
	}
	if !current {
		return
	}
	if limit, ok := c.limitedUsers[user]; ok {
		if time.Now().Unix() >= limit.end {
			one := []api.UserInfo{user}
			if c.UpdateInboundLimiter(c.Tag, &one) == nil {
				delete(c.limitedUsers, user)
			}
		}
		return
	}
	threshold := int64(cfg.Limit) * 1000000 * int64(c.config.UpdatePeriodic) / 8
	if up <= threshold && down <= threshold {
		delete(c.warnedUsers, user)
		return
	}
	c.warnedUsers[user]++
	if c.warnedUsers[user] <= cfg.WarnTimes {
		return
	}
	limited := user
	limited.SpeedLimit = uint64(cfg.LimitSpeed) * 1000000 / 8
	one := []api.UserInfo{limited}
	if c.UpdateInboundLimiter(c.Tag, &one) == nil {
		c.limitedUsers[user] = LimitInfo{end: time.Now().Unix() + int64(cfg.LimitDuration)*60,
			currentSpeedLimit: cfg.LimitSpeed, originSpeedLimit: user.SpeedLimit}
		delete(c.warnedUsers, user)
	}
}
