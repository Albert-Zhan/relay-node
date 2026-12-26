package controller

import (
	"context"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/xtls/xray-core/core"
)

func (c *Controller) fetchedUsersRevision() string {
	if client, ok := c.apiClient.(api.UsersRevisionClient); ok {
		return client.FetchedUsersRevision()
	}
	return ""
}
func (c *Controller) fetchedRulesRevision() string {
	if client, ok := c.apiClient.(api.RuntimeClient); ok {
		return client.FetchedRulesRevision()
	}
	return ""
}
func (c *Controller) ListenerReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.listenerReadyLocked(c.certificateExpired(time.Now()))
}

func (c *Controller) listenerReadyLocked(expired bool) bool {
	return !expired && c.running && !c.suspended && !c.waitingRouting && !c.nodeDirty && c.plan != nil
}

func (c *Controller) reportRuntimeContext(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dispatcher != nil {
		if active, refused := c.dispatcher.DrainLimitStats(c.Tag); refused > 0 {
			c.logger.WithField("active", active).WithField("refused", refused).Warn("Connection limits reached since last report")
		}
	}
	client, ok := c.requestClient(ctx).(api.RuntimeClient)
	if !ok || c.nodeInfo == nil || c.nodeInfo.StatusVersion != 1 {
		return
	}
	state := "running"
	expired := c.certificateExpired(time.Now())
	ready := c.listenerReadyLocked(expired)
	if !c.running {
		state = "stopped"
	} else if c.waitingCertificate || expired {
		state = "waiting_certificate"
	} else if c.suspended {
		state = "suspended"
	} else if c.waitingRouting || c.nodeDirty || c.syncError != "" || c.routingError != "" {
		state = "degraded"
	}
	status := api.RuntimeStatus{ObservedAt: time.Now().Unix(), State: state, ListenerReady: ready, AppliedConfigRevision: c.appliedConfigRevision, AppliedRulesRevision: c.appliedRulesRevision, RelayNodeVersion: api.RuntimeVersion, CoreVersion: core.Version(), ReportInterval: c.config.UpdatePeriodic, LastError: c.syncError, TrafficError: c.trafficError, StorageError: c.storageError}
	if c.nodeInfo.RoutingVersion == 1 {
		status.RoutingVersion = 1
		if c.nodeInfo.GeodataVersion == 1 {
			status.GeodataVersion = 1
			status.AttemptedRoutingRevision = c.attemptedRoutingRevision
		}
		status.AppliedRoutingRevision = c.appliedRoutingRevision
		status.RoutingError = c.routingError
		if c.dispatcher.Egress != nil {
			status.RoutingHealth = c.dispatcher.Egress.Health(c.Identity())
		}
	}
	if ready && c.nodeInfo.ListenIPv6 != "" {
		status.ListenIPVersion = 2
		status.ListenIP, status.ListenIPv6 = c.nodeInfo.ListenIP, c.nodeInfo.ListenIPv6
	} else if ready && c.nodeInfo.ListenIP != "" {
		status.ListenIPVersion, status.ListenIP = 1, c.nodeInfo.ListenIP
	}
	if c.nodeInfo.UsersStatusVersion == 1 {
		status.UsersStatusVersion = 1
		status.AppliedUsersRevision = c.appliedUsersRevision
		status.UsersError = c.usersError
	}
	for _, row := range c.pending {
		status.UnsavedBytes += row.Upload + row.Download
	}
	if c.trafficQueue != nil {
		stats, err := c.trafficQueue.Stats(c.Identity())
		if err != nil {
			status.StorageError = "traffic_queue_read_failed"
		} else {
			status.PendingBatches = stats.Batches
			status.PendingBytes = stats.Bytes
			status.StorageBytes = stats.StorageBytes
			status.OldestPendingAt = stats.Oldest
		}
	}
	if c.nodeInfo.AuditStatusVersion == 1 {
		c.fillAuditRuntime(&status)
	}
	if err := sendWithoutStateLock(c, func() error { return client.ReportRuntime(status) }); err != nil {
		c.logger.Warn("Runtime status report failed; will retry")
	}
}

func (c *Controller) fillAuditRuntime(status *api.RuntimeStatus) {
	status.AuditStatusVersion = 1
	status.AuditLastError = c.auditError
	status.AuditStorageError = c.auditStorageError
	var delta int64
	if c.dispatcher != nil && c.dispatcher.RuleManager != nil {
		n, h := c.dispatcher.RuleManager.Buffered(c.Tag)
		status.AuditBufferedEvents = n
		status.AuditBufferedHits = h
		n = c.dispatcher.RuleManager.Dropped(c.Tag)
		delta = n - c.auditDropSeen
		if delta < 0 {
			delta = n
		}
	}
	status.AuditBufferedEvents += int64(len(c.pendingDetect))
	for r := range c.pendingDetect {
		status.AuditBufferedHits = addCount(status.AuditBufferedHits, max(1, r.Count))
	}
	status.AuditDroppedTotal = addCount(c.auditDropPending, delta)
	if c.trafficQueue != nil {
		s, err := c.trafficQueue.AuditStats(c.Identity())
		if err != nil {
			status.AuditStorageError = "audit_queue_read_failed"
			return
		}
		status.AuditPendingEvents = s.Events
		status.AuditPendingHits = s.Hits
		status.AuditStorageBytes = s.StorageBytes
		status.AuditOldestPendingAt = s.Oldest
		status.AuditLastSuccessAt = s.LastSuccess
		status.AuditDroppedTotal = addCount(s.Dropped, status.AuditDroppedTotal)
		if status.AuditLastError == "" {
			status.AuditLastError = s.LastError
		}
	}
}
