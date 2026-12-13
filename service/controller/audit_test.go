package controller

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/rule"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
)

type auditFake struct {
	*fakeAPI
	reportAudit func(*[]api.DetectResult) error
}

func (f *auditFake) ReportIllegal(rows *[]api.DetectResult) error { return f.reportAudit(rows) }
func auditController(t *testing.T, q *trafficqueue.Queue) *Controller {
	c, _, client := trafficController(t)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 1}
	c.SetTrafficQueue(q)
	c.nodeInfo = &api.NodeInfo{AuditStatusVersion: 1}
	c.dispatcher = &mydispatcher.DefaultDispatcher{RuleManager: rule.New()}
	c.apiClient = &auditFake{client, func(*[]api.DetectResult) error { return nil }}
	return c
}
func TestAuditFailureRecoveryAndRuntimeMetrics(t *testing.T) {
	dir := t.TempDir()
	q, err := trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	c := auditController(t, q)
	c.dispatcher.RuleManager.UpdateRule(c.Tag, []api.DetectRule{{ID: 1, Pattern: regexp.MustCompile("example"), Action: "block"}})
	c.dispatcher.RuleManager.DetectConnection(c.Tag, "tcp:example.com:443", "tcp:example.com:443", "node|42", "")
	var firstID string
	c.apiClient.(*auditFake).reportAudit = func(rows *[]api.DetectResult) error { firstID = (*rows)[0].EventID; return errors.New("response lost") }
	if c.flushAudit() == nil || len(c.pendingDetect) != 0 {
		t.Fatal("audit failure ignored or not staged")
	}
	q.AddAuditDrops(c.Identity(), 7)
	q.Close()
	q, err = trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	next := auditController(t, q)
	var status api.RuntimeStatus
	next.fillAuditRuntime(&status)
	if status.AuditPendingEvents != 1 || status.AuditDroppedTotal != 7 || status.AuditLastError != "audit_report_failed" {
		t.Fatal(status)
	}
	next.apiClient.(*auditFake).reportAudit = func(rows *[]api.DetectResult) error {
		if len(*rows) != 1 || (*rows)[0].EventID != firstID {
			t.Fatal(rows)
		}
		return nil
	}
	if err = next.flushAudit(); err != nil {
		t.Fatal(err)
	}
	s, _ := q.AuditStats(next.Identity())
	if s.Events != 0 || s.LastSuccess == nil {
		t.Fatal(s)
	}
}
func TestUnstagedAuditTransferAndQuotaFailure(t *testing.T) {
	q, err := trafficqueue.Open(t.TempDir(), 1<<20, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c := auditController(t, q)
	c.dispatcher.RuleManager.UpdateRule(c.Tag, []api.DetectRule{{ID: 1, Pattern: regexp.MustCompile("example"), Action: "log"}})
	c.dispatcher.RuleManager.DetectConnection(c.Tag, "tcp:example.com:443", "tcp:example.com:443", "node|42", "")
	if err = c.persistAudit(); !errors.Is(err, trafficqueue.ErrFull) {
		t.Fatal(err)
	}
	rows, dropped := c.PendingAudit()
	next := auditController(t, q)
	next.AdoptAudit(rows, dropped)
	var status api.RuntimeStatus
	next.fillAuditRuntime(&status)
	if status.AuditBufferedEvents != 1 || len(next.pendingDetect) != 1 {
		t.Fatal(status)
	}
	if len(c.pendingDetect) != 1 || c.auditStorageError == "" {
		t.Fatal("quota failure lost memory or error")
	}
}

func (c *Controller) flushAudit() error { return c.flushAuditContext(context.Background()) }
