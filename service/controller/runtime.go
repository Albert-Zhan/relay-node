package controller

import (
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/xtls/xray-core/core"
)

func (c *Controller) fetchedRulesRevision() string {
	if client, ok := c.apiClient.(api.RuntimeClient); ok {
		return client.FetchedRulesRevision()
	}
	return ""
}
func (c *Controller) reportRuntime() { c.mu.Lock(); defer c.mu.Unlock(); c.reportRuntimeLocked() }
func (c *Controller) reportRuntimeLocked() {
	client, ok := c.apiClient.(api.RuntimeClient)
	if !ok || c.nodeInfo == nil || c.nodeInfo.StatusVersion != 1 {
		return
	}
	state := "running"
	ready := c.running && !c.suspended && !c.nodeDirty && len(c.plans) > 0
	if !c.running {
		state = "stopped"
	} else if c.waitingCertificate {
		state = "waiting_certificate"
	} else if c.suspended {
		state = "suspended"
	} else if c.nodeDirty || c.syncError != "" {
		state = "degraded"
	}
	status := api.RuntimeStatus{RulesDisabled: c.config.DisableGetRule, ObservedAt: time.Now().Unix(), State: state, ListenerReady: ready, AppliedConfigRevision: c.appliedConfigRevision, AppliedRulesRevision: c.appliedRulesRevision, XrayrVersion: api.RuntimeVersion, CoreVersion: core.Version(), ReportInterval: c.config.UpdatePeriodic, LastError: c.syncError, TrafficError: c.trafficError, StorageError: c.storageError}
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
	if err := client.ReportRuntime(status); err != nil {
		c.logger.Warn("Runtime status report failed; will retry")
	}
}
