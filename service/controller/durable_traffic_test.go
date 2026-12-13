package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
)

type managedFake struct {
	*fakeAPI
	batch func(string, []api.UserTraffic) error
}
type timedManagedFake struct {
	*managedFake
	timed func(string, []api.UserTraffic, time.Time) error
}

func (f *timedManagedFake) ReportTrafficBatchAt(id string, rows []api.UserTraffic, at time.Time) error {
	return f.timed(id, rows, at)
}
func TestTimedTrafficRetryAndLegacyQueueUpgrade(t *testing.T) {
	dir := t.TempDir()
	q, err := trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	c, _, client := trafficController(t)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 9}
	c.nodeInfo = &api.NodeInfo{TrafficVersion: 1, TrafficTimeVersion: 1}
	c.SetTrafficQueue(q)
	legacyCalls := 0
	timedCalls := 0
	var stamp time.Time
	var batchID string
	fake := &timedManagedFake{managedFake: &managedFake{client, func(string, []api.UserTraffic) error { legacyCalls++; return nil }}, timed: func(id string, rows []api.UserTraffic, at time.Time) error {
		timedCalls++
		batchID, stamp = id, at
		return errors.New("response lost")
	}}
	c.apiClient = fake
	if err = q.Enqueue(c.Identity(), "v1", []api.UserTraffic{{UID: 1, Upload: 3}}); err != nil {
		t.Fatal(err)
	}
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 7}
	if c.flushTraffic() == nil || legacyCalls != 1 || timedCalls != 1 || stamp.IsZero() {
		t.Fatal("queue upgrade changed old wire format", legacyCalls, timedCalls, stamp)
	}
	q.Close()
	q, err = trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c.SetTrafficQueue(q)
	c.nodeInfo.TrafficTimeVersion = 0
	if c.flushTraffic() == nil {
		t.Fatal("timed batch silently downgraded")
	}
	fake.timed = func(id string, rows []api.UserTraffic, at time.Time) error {
		if id != batchID || !at.Equal(stamp) || rows[0].Upload != 7 {
			t.Fatal("retry changed frozen sample", id, at, rows)
		}
		return nil
	}
	c.nodeInfo.TrafficTimeVersion = 1
	if err = c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	stats, err := q.Stats(c.Identity())
	if err != nil || stats.Batches != 0 {
		t.Fatal("acknowledged timed batch remained", stats, err)
	}
}

func (f *managedFake) ReportTrafficBatch(id string, rows []api.UserTraffic) error {
	return f.batch(id, rows)
}
func TestDurableAmbiguousDeliveryRetainsIdentityAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	q, err := trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	c, _, client := trafficController(t)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 7}
	c.nodeInfo = &api.NodeInfo{TrafficVersion: 1}
	c.SetTrafficQueue(q)
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 100}
	var originalID string
	c.apiClient = &managedFake{client, func(id string, rows []api.UserTraffic) error {
		originalID = id
		return errors.New("response lost after commit")
	}}
	if c.flushTraffic() == nil {
		t.Fatal("failure ignored")
	}
	if len(c.pending) != 0 {
		t.Fatal("staged rows retained in memory")
	}
	q.Close()
	q, err = trafficqueue.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	next, _, nextClient := trafficController(t)
	next.clientInfo = c.clientInfo
	next.nodeInfo = c.nodeInfo
	next.SetTrafficQueue(q)
	next.apiClient = &managedFake{nextClient, func(id string, rows []api.UserTraffic) error {
		if id != originalID || len(rows) != 1 || rows[0].Upload != 100 {
			t.Fatal(id, rows)
		}
		return nil
	}}
	if err = next.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	stats, _ := q.Stats(next.Identity())
	if stats.Batches != 0 {
		t.Fatal("acknowledged batch retained")
	}
}
func TestQueueWriteFailureRetainsUnstagedTraffic(t *testing.T) {
	q, err := trafficqueue.Open(t.TempDir(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c, _, _ := trafficController(t)
	c.SetTrafficQueue(q)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 1}
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 99}
	if err = c.flushTraffic(); !errors.Is(err, trafficqueue.ErrFull) {
		t.Fatal(err)
	}
	if c.pending[1].Upload != 99 || c.storageError == "" {
		t.Fatal("unstaged bytes lost or no status")
	}
}

func TestFullQueueRestagesAfterAcknowledgement(t *testing.T) {
	q, err := trafficqueue.Open(t.TempDir(), 80)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c, _, client := trafficController(t)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 1}
	c.SetTrafficQueue(q)
	row := []api.UserTraffic{{UID: 1, Upload: 10}}
	for range 2 {
		if err = q.Enqueue(c.Identity(), "v1", row); err != nil {
			t.Fatal(err)
		}
	}
	c.pending[1] = api.UserTraffic{UID: 1, Upload: 99}
	client.report = func(*[]api.UserTraffic) error { return nil }
	if err = c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	if len(c.pending) != 0 || c.storageError != "" {
		t.Fatal("freed capacity was not used before shutdown")
	}
	stats, _ := q.Stats(c.Identity())
	if stats.Bytes != 99 {
		t.Fatal(stats)
	}
}

func TestDurableFlushDrainsMoreThanTwentyBatches(t *testing.T) {
	q, err := trafficqueue.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	c, _, client := trafficController(t)
	c.clientInfo = api.ClientInfo{APIHost: "http://panel.test", NodeID: 1}
	c.SetTrafficQueue(q)
	received := 0
	client.report = func(rows *[]api.UserTraffic) error { received += len(*rows); return nil }
	for i := 1; i <= 12000; i++ {
		c.pending[i] = api.UserTraffic{UID: i, Upload: 1}
	}
	if err := c.flushTraffic(); err != nil {
		t.Fatal(err)
	}
	s, err := q.Stats(c.Identity())
	if err != nil || s.Batches != 0 || received != 12000 {
		t.Fatalf("reported %d rows, pending %d: %v", received, s.Batches, err)
	}
}
