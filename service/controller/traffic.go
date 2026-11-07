package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/trafficqueue"
)

// collectTraffic drains counters atomically into an in-memory pending queue.
// New bytes go to the next interval while an HTTP report is in flight.
func (c *Controller) collectTraffic() {
	c.collectTrafficAt(time.Now())
}

func (c *Controller) collectTrafficAt(now time.Time) {
	elapsed := time.Duration(0)
	if !c.trafficSample.IsZero() {
		elapsed = now.Sub(c.trafficSample)
	}
	c.trafficSample = now
	current := make(map[string]api.UserInfo, len(*c.userList))
	for _, user := range *c.userList {
		current[c.buildUserTag(&user)] = user
	}
	for tag, user := range c.trafficUsers {
		var up, down int64
		if counter := c.stm.GetCounter("user>>>" + tag + ">>>traffic>>>uplink"); counter != nil {
			up = counter.Set(0)
		}
		if counter := c.stm.GetCounter("user>>>" + tag + ">>>traffic>>>downlink"); counter != nil {
			down = counter.Set(0)
		}
		actual, exists := current[tag]
		if exists && actual == user {
			c.updateAutoLimit(user, up, down, elapsed, now)
		}
		if !exists && c.dispatcher != nil {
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

func (c *Controller) flushTraffic() error { return c.flushTrafficContext(context.Background()) }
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
	const maxRows = 500
	const maxBytes int64 = 1 << 40
	for len(c.pending) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows := c.pendingTraffic()
		batch := make([]api.UserTraffic, 0, maxRows)
		var up, down int64
		for _, row := range rows {
			row.Upload = min(row.Upload, maxBytes-up)
			row.Download = min(row.Download, maxBytes-down)
			if row.Upload < 0 || row.Download < 0 {
				return fmt.Errorf("negative pending traffic")
			}
			batch = append(batch, row)
			up += row.Upload
			down += row.Download
			if len(batch) == maxRows || up == maxBytes || down == maxBytes {
				break
			}
		}
		if err := sendWithoutStateLock(c, func() error { return client.ReportUserTraffic(&batch) }); err != nil {
			return err
		}
		for _, row := range batch {
			rest := c.pending[row.UID]
			rest.Upload -= row.Upload
			rest.Download -= row.Download
			if rest.Upload == 0 && rest.Download == 0 {
				delete(c.pending, row.UID)
			} else {
				c.pending[row.UID] = rest
			}
		}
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
		old.UID, old.Email = value.UID, value.Email
		old.Upload += value.Upload
		old.Download += value.Download
		c.pending[value.UID] = old
	}
}

func (c *Controller) Identity() string {
	return trafficqueue.Identity(c.clientInfo.APIHost, c.clientInfo.NodeID)
}

func (c *Controller) updateAutoLimit(user api.UserInfo, up, down int64, elapsed time.Duration, now time.Time) {
	cfg := c.config.AutoSpeedLimitConfig
	if cfg == nil || cfg.Limit <= 0 {
		return
	}
	if limit, ok := c.limitedUsers[user]; ok {
		if now.Unix() >= limit.end {
			one := []api.UserInfo{user}
			if c.UpdateInboundLimiter(c.Tag, &one) == nil {
				delete(c.limitedUsers, user)
			}
		}
		return
	}
	if elapsed <= 0 {
		return
	}
	// Counter drains can happen early during updates or late after slow I/O.
	// Use the actual sampling window; float arithmetic also avoids overflow of
	// the old limit * configured-period integer multiplication.
	threshold := float64(cfg.Limit) * 1000000 * elapsed.Seconds() / 8
	if float64(up) <= threshold && float64(down) <= threshold {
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
		c.limitedUsers[user] = LimitInfo{end: now.Unix() + int64(cfg.LimitDuration)*60,
			currentSpeedLimit: cfg.LimitSpeed, originSpeedLimit: user.SpeedLimit}
		delete(c.warnedUsers, user)
	}
}
