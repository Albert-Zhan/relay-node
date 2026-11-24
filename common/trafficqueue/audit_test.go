package trafficqueue

import (
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func auditEvent() api.DetectResult {
	return api.DetectResult{UID: 1, RuleID: 2, EventID: "12345678-1234-4321-8123-123456789abc", Destination: "tcp:example.com:443", Action: "block", Count: 3, FirstSeen: time.Now().Unix(), LastSeen: time.Now().Unix()}
}
func TestAuditQuotaIsolationIdentityAndAcknowledgement(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	event := auditEvent()
	event.MatchReason = "public_tracker"
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{event}); err != ErrFull {
		t.Fatal(err)
	}
	if err = q.Enqueue("panel|1", "legacy", []api.UserTraffic{{UID: 1, Upload: 7}}); err != nil {
		t.Fatal("audit full consumed traffic quota", err)
	}
	q.Close()
	q, err = Open(dir, 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{event, event}); err != nil {
		t.Fatal(err)
	}
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{event}); err != nil {
		t.Fatal(err)
	}
	changed := event
	changed.Count++
	if q.EnqueueAudit("panel|1", []api.DetectResult{changed}) == nil {
		t.Fatal("immutable event overwritten")
	}
	q.AddAuditDrops("panel|1", 5)
	q.SetAuditError("panel|1", "audit_report_failed")
	q.Close()
	q, err = Open(dir, 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	rows, err := q.PeekAudit("panel|1")
	if err != nil || len(rows) != 1 || rows[0] != event {
		t.Fatal(rows, err)
	}
	if q.AckAudit("panel|2", rows) == nil {
		t.Fatal("cross-node acknowledgement")
	}
	stats, err := q.AuditStats("panel|1")
	if err != nil || stats.Events != 1 || stats.Hits != 3 || stats.Dropped != 5 || stats.LastError != "audit_report_failed" {
		t.Fatal(stats, err)
	}
	if err = q.AckAudit("panel|1", rows); err != nil {
		t.Fatal(err)
	}
	stats, err = q.AuditStats("panel|1")
	if err != nil || stats.Events != 0 || stats.LastSuccess == nil || stats.LastError != "" || stats.Dropped != 5 {
		t.Fatal(stats, err)
	}
	traffic, _ := q.Peek("panel|1")
	if traffic == nil {
		t.Fatal("audit ack touched traffic")
	}
}
func TestVersionOneMigrationPreservesTraffic(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	q.Enqueue("panel|1", "v1", []api.UserTraffic{{UID: 1, Upload: 7}})
	old, _ := q.Peek("panel|1")
	for _, sql := range []string{"DROP TABLE audit_events", "DROP TABLE audit_metrics", "PRAGMA user_version=1"} {
		if _, err = q.db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	q.Close()
	q, err = Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	current, _ := q.Peek("panel|1")
	if current == nil || current.ID != old.ID {
		t.Fatal("traffic changed during migration")
	}
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{auditEvent()}); err != nil {
		t.Fatal(err)
	}
}
