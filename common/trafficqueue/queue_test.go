package trafficqueue

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestRecoveryLockAndCapacity(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir, 256)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := Open(dir, 256); err == nil {
		other.Close()
		t.Fatal("second owner accepted")
	}
	rows := []api.UserTraffic{{UID: 1, Upload: 42, Download: 7}}
	if err = q.Enqueue("panel|1", "v1", rows); err != nil {
		t.Fatal(err)
	}
	first, err := q.Peek("panel|1")
	if err != nil || first == nil {
		t.Fatal(first, err)
	}
	q.Close()
	q, err = Open(dir, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	again, err := q.Peek("panel|1")
	if err != nil || again.ID != first.ID || again.Rows[0].Upload != 42 {
		t.Fatal(again, err)
	}
	if b, _ := q.Peek("panel|2"); b != nil {
		t.Fatal("cross-node queue leak")
	}
	if err = q.Ack("panel|2", again.ID); err == nil {
		t.Fatal("wrong identity ack accepted")
	}
	for i := 0; i < 100; i++ {
		err = q.Enqueue("panel|1", "v1", rows)
		if errors.Is(err, ErrFull) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(err, ErrFull) {
		t.Fatal("queue exceeded capacity")
	}
	if err = q.Ack("panel|1", again.ID); err != nil {
		t.Fatal(err)
	}
	stats, err := q.Stats("panel|1")
	if err != nil || stats.StorageBytes > 256 || stats.Oldest == nil {
		t.Fatal(stats, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "traffic.db"))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("database permissions: %v %v", info, err)
		}
	}
}
func TestCrashHelper(t *testing.T) {
	dir := os.Getenv("RELAY_NODE_TEST_QUEUE_CRASH")
	if dir == "" {
		return
	}
	q, err := Open(dir, 1<<20)
	if err != nil {
		os.Exit(2)
	}
	if q.Enqueue("panel|1", "v1", []api.UserTraffic{{UID: 7, Upload: 123}}) != nil {
		os.Exit(3)
	}
	if q.EnqueueAudit("panel|1", []api.DetectResult{{UID: 7, RuleID: 1, EventID: "12345678-1234-4321-8123-123456789abc", Destination: "tcp:example.com:443", Action: "block", Count: 3, FirstSeen: time.Now().Unix(), LastSeen: time.Now().Unix()}}) != nil {
		os.Exit(4)
	}
	if q.AddAuditDrops("panel|1", 9) != nil {
		os.Exit(5)
	}
	fmt.Println("committed")
	select {}
}
func TestCommittedWALSurvivesProcessKill(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelper$")
	cmd.Env = append(os.Environ(), "RELAY_NODE_TEST_QUEUE_CRASH="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "committed" {
		t.Fatal("child did not commit")
	}
	if other, err := Open(dir, 1<<20); err == nil {
		other.Close()
		t.Fatal("second process acquired a live queue")
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	q, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	batch, err := q.Peek("panel|1")
	if err != nil || batch == nil || batch.Rows[0].Upload != 123 {
		t.Fatal(batch, err)
	}
	audit, err := q.PeekAudit("panel|1")
	if err != nil || len(audit) != 1 || audit[0].Count != 3 {
		t.Fatal(audit, err)
	}
	stats, err := q.AuditStats("panel|1")
	if err != nil || stats.Dropped != 9 {
		t.Fatal(stats, err)
	}

}

func TestNewerQueueFormatRejected(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.db.Exec("PRAGMA user_version=3"); err != nil {
		t.Fatal(err)
	}
	q.Close()
	if reopened, err := Open(dir, 1<<20); err == nil {
		reopened.Close()
		t.Fatal("newer queue format silently opened")
	}
}
