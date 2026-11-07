package controller

import (
	"errors"

	"github.com/XrayR-project/XrayR/api"
)

func addCount(a, b int64) int64 {
	const max = int64(1<<63 - 1)
	if b > max-a {
		return max
	}
	return a + b
}
func (c *Controller) captureAudit(tag string, force bool) { c.captureAuditMode(tag, force, true) }
func (c *Controller) captureAuditMode(tag string, force, includeLegacy bool) {
	if c.dispatcher == nil || c.dispatcher.RuleManager == nil {
		return
	}
	if c.pendingDetect == nil {
		c.pendingDetect = map[api.DetectResult]bool{}
	}
	if c.auditDropSeen == nil {
		c.auditDropSeen = map[string]int64{}
	}
	dropped := c.dispatcher.RuleManager.Dropped(tag)
	delta := dropped - c.auditDropSeen[tag]
	if delta < 0 {
		delta = dropped
	}
	c.auditDropPending = addCount(c.auditDropPending, delta)
	c.auditDropSeen[tag] = dropped
	if len(c.pendingDetect) >= 4096 && !force {
		return
	}
	rows, err := c.dispatcher.RuleManager.GetDetectResultMode(tag, includeLegacy)
	if err != nil {
		return
	}
	for _, r := range *rows {
		if c.pendingDetect[r] {
			continue
		}
		if len(c.pendingDetect) >= 8192 {
			c.auditDropPending = addCount(c.auditDropPending, max(1, r.Count))
			continue
		}
		c.pendingDetect[r] = true
	}
}
func (c *Controller) persistAudit() error { return c.persistAuditMode(true) }
func (c *Controller) persistAuditMode(includeLegacy bool) error {
	c.captureAuditMode(c.Tag, false, includeLegacy)
	if c.trafficQueue == nil {
		return nil
	}
	c.auditStorageError = ""
	var dropErr error
	if c.auditDropPending > 0 {
		if err := c.trafficQueue.AddAuditDrops(c.Identity(), c.auditDropPending); err != nil {
			c.auditStorageError = "audit_queue_write_failed"
			dropErr = err
		} else {
			c.auditDropPending = 0
		}
	}
	var stageErr error
	for len(c.pendingDetect) > 0 {
		rows := c.auditChunk()
		if err := c.trafficQueue.EnqueueAudit(c.Identity(), rows); err != nil {
			stageErr = err
			c.auditStorageError = "audit_queue_write_failed"
			break
		}
		for _, r := range rows {
			delete(c.pendingDetect, r)
		}
	}
	return errors.Join(dropErr, stageErr)
}
func (c *Controller) flushAudit() error {
	if c.trafficQueue == nil {
		c.captureAudit(c.Tag, false)
		for len(c.pendingDetect) > 0 {
			rows := c.auditChunk()
			if err := c.apiClient.ReportIllegal(&rows); err != nil {
				c.auditError = "audit_report_failed"
				return err
			}
			for _, r := range rows {
				delete(c.pendingDetect, r)
			}
		}
		c.auditError = ""
		return nil
	}
	stageErr := c.persistAudit()

	sent := 0
	for range 20 {
		rows, err := c.trafficQueue.PeekAudit(c.Identity())
		if err != nil {
			c.auditStorageError = "audit_queue_read_failed"
			return errors.Join(stageErr, err)
		}
		if len(rows) == 0 {
			break
		}
		if err = c.apiClient.ReportIllegal(&rows); err != nil {
			c.auditError = "audit_report_failed"
			if e := c.trafficQueue.SetAuditError(c.Identity(), c.auditError); e != nil {
				c.auditStorageError = "audit_queue_write_failed"
			}
			return errors.Join(stageErr, err)
		}
		if err = c.trafficQueue.AckAudit(c.Identity(), rows); err != nil {
			c.auditStorageError = "audit_queue_ack_failed"
			return errors.Join(stageErr, err)
		}
		c.auditError = ""
		sent++
	}
	// Reuse newly freed capacity before returning, including on shutdown.
	if stageErr != nil && sent > 0 {
		stageErr = c.persistAudit()
	}
	return stageErr
}
func (c *Controller) auditChunk() []api.DetectResult {
	rows := make([]api.DetectResult, 0, 200)
	for r := range c.pendingDetect {
		rows = append(rows, r)
		if len(rows) == 200 {
			break
		}
	}
	return rows
}

func (c *Controller) flushAuditFinal() error {
	first := c.flushAudit()
	c.captureAudit(c.Tag, true)
	return errors.Join(first, c.flushAudit())
}
func (c *Controller) PendingAudit() ([]api.DetectResult, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows := make([]api.DetectResult, 0, len(c.pendingDetect))
	for r := range c.pendingDetect {
		rows = append(rows, r)
	}
	return rows, c.auditDropPending
}
func (c *Controller) AdoptAudit(rows []api.DetectResult, dropped int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pendingDetect == nil {
		c.pendingDetect = map[api.DetectResult]bool{}
	}
	for _, r := range rows {
		if c.pendingDetect[r] {
			continue
		}
		if len(c.pendingDetect) >= 8192 {
			c.auditDropPending = addCount(c.auditDropPending, max(1, r.Count))
		} else {
			c.pendingDetect[r] = true
		}
	}
	c.auditDropPending = addCount(c.auditDropPending, dropped)
}
