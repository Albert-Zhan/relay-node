package trafficqueue

import (
	"fmt"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestUsageTracksRollbackPurgeAndReopen(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if q != nil {
			q.Close()
		}
	}()
	for _, id := range []string{"panel|1", "panel|2"} {
		if err := q.Enqueue(id, "v1", []api.UserTraffic{{UID: 1, Upload: 7, Download: 3}}); err != nil {
			t.Fatal(err)
		}
		if err := q.EnqueueAudit(id, []api.DetectResult{auditEvent()}); err != nil {
			t.Fatal(err)
		}
	}
	assertUsage := func(id string, batches, events int64) {
		t.Helper()
		s, err := q.Stats(id)
		if err != nil || s.Batches != batches || s.Bytes != 10*batches || (s.Oldest == nil) != (batches == 0) {
			t.Fatal(s, err)
		}
		a, err := q.AuditStats(id)
		if err != nil || a.Events != events || a.Hits != 3*events || (a.Oldest == nil) != (events == 0) {
			t.Fatal(a, err)
		}
	}
	// A partially matching acknowledgement must roll back both rows and usage.
	event := auditEvent()
	other := event
	other.EventID = "00000000-0000-4000-8000-000000000000"
	if q.AckAudit("panel|1", []api.DetectResult{event, other}) == nil {
		t.Fatal("partial acknowledgement accepted")
	}
	assertUsage("panel|1", 1, 1)
	if err := q.AckAudit("panel|1", []api.DetectResult{event}); err != nil {
		t.Fatal(err)
	}
	if err := func() error { _, err := q.db.Exec("DELETE FROM batches WHERE identity=?", "panel|1"); return err }(); err != nil {
		t.Fatal(err)
	}
	assertUsage("panel|1", 0, 0)
	assertUsage("panel|2", 1, 1)
	assertUsage("", 0, 0)
	assertUsage("missing", 0, 0)
	var traffic, audit int
	if err := q.db.QueryRow("SELECT items FROM queue_usage WHERE kind='traffic' AND identity=''").Scan(&traffic); err != nil {
		t.Fatal(err)
	}
	if err := q.db.QueryRow("SELECT items FROM queue_usage WHERE kind='audit' AND identity=''").Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if traffic != 1 || audit != 1 {
		t.Fatal(traffic, audit)
	}
	// Usage is derived, so startup can reconstruct it from committed payloads.
	if _, err := q.db.Exec("DELETE FROM queue_usage"); err != nil {
		t.Fatal(err)
	}
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	q, err = Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage("panel|1", 0, 0)
	assertUsage("panel|2", 1, 1)
}

func TestMachineQueueSharesAndResize(t *testing.T) {
	q, err := Open(t.TempDir(), 512, 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.SetNodeCount(2)
	rows := []api.UserTraffic{{UID: 1, Upload: 5, Download: 7}}
	for range 50 {
		if err = q.Enqueue("panel|1", "v1", rows); err != nil {
			break
		}
	}
	if err != ErrFull {
		t.Fatal(err)
	}
	if err = q.Enqueue("panel|2", "v1", rows); err != nil {
		t.Fatal("sibling starved", err)
	}
	event := auditEvent()
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{event}); err != nil {
		t.Fatal(err)
	}
	if err = q.SetLimits(128, 128); err != nil {
		t.Fatal(err)
	}
	if err = q.EnqueueAudit("panel|1", []api.DetectResult{event}); err != nil {
		t.Fatal("retry after shrink", err)
	}
	if err = q.Enqueue("panel|1", "v1", rows); err != ErrFull {
		t.Fatal(err)
	}
	if err = q.SetLimits(4096, 1024); err != nil {
		t.Fatal(err)
	}
	if err = q.Enqueue("panel|1", "v1", rows); err != nil {
		t.Fatal(err)
	}
	for j := 0; j < 10; j++ {
		event.EventID = fmt.Sprintf("12345678-1234-4321-8123-%012d", j)
		if err = q.EnqueueAudit("panel|1", []api.DetectResult{event}); err != nil {
			break
		}
	}
	if err != ErrFull {
		t.Fatal(err)
	}
	if err = q.EnqueueAudit("panel|2", []api.DetectResult{event}); err != nil {
		t.Fatal("audit sibling starved", err)
	}
}
