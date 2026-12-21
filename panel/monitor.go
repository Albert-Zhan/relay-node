package panel

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Albert-Zhan/relay-node/api/relaypanel"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	log "github.com/sirupsen/logrus"
)

type counters struct {
	at                  time.Time
	ticks, idle, rx, tx uint64
	netOK               bool
}

// Linux host metrics exclude loopback. Missing procfs measurements remain null.
func sample(prev counters, s *relaypanel.MachineStatus) counters {
	now := counters{at: time.Now()}
	if raw, e := os.ReadFile("/proc/stat"); e == nil {
		var user, nice, system, idle, wait, irq, soft, steal uint64
		if n, _ := fmt.Sscanf(string(raw), "cpu %d %d %d %d %d %d %d %d", &user, &nice, &system, &idle, &wait, &irq, &soft, &steal); n == 8 {
			now.ticks = user + nice + system + idle + wait + irq + soft + steal
			now.idle = idle + wait
			if prev.ticks > 0 && now.ticks > prev.ticks && now.idle >= prev.idle && now.idle-prev.idle <= now.ticks-prev.ticks {
				pct := 100 * (1 - float64(now.idle-prev.idle)/float64(now.ticks-prev.ticks))
				s.CPU = &pct
			}
		}
	}
	var available uint64
	for _, file := range []string{"/proc/meminfo", "/proc/self/status"} {
		raw, _ := os.ReadFile(file)
		for line := range strings.SplitSeq(string(raw), "\n") {
			var field string
			var kb uint64
			if n, _ := fmt.Sscan(line, &field, &kb); n != 2 {
				continue
			}
			v := kb * 1024
			switch field {
			case "MemTotal:":
				s.Total = &v
			case "MemAvailable:":
				available = v
			case "VmRSS:":
				s.RSS = &v
			}
		}
	}
	if s.Total != nil && available > 0 && available <= *s.Total {
		used := *s.Total - available
		s.Memory = &used
	}
	if raw, e := os.ReadFile("/proc/net/dev"); e == nil {
		for line := range strings.SplitSeq(string(raw), "\n") {
			dev, row, found := strings.Cut(line, ":")
			if !found || strings.TrimSpace(dev) == "lo" {
				continue
			}
			var rx, tx, skip uint64
			if n, _ := fmt.Sscan(row, &rx, &skip, &skip, &skip, &skip, &skip, &skip, &skip, &tx); n == 9 {
				now.rx += rx
				now.tx += tx
				now.netOK = true
			}
		}
		if dt := now.at.Sub(prev.at).Seconds(); dt > 0 && now.netOK && prev.netOK && now.rx >= prev.rx && now.tx >= prev.tx {
			rx := uint64(float64(now.rx-prev.rx) * 8 / dt)
			tx := uint64(float64(now.tx-prev.tx) * 8 / dt)
			s.Rx = &rx
			s.Tx = &tx
		}
	}
	return now
}
func (p *Panel) monitorMachine(ctx context.Context, client *relaypanel.APIClient) {
	d := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	last := sample(counters{}, new(relaypanel.MachineStatus))
	tick := time.NewTimer(2 * time.Second)
	defer tick.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var status relaypanel.MachineStatus
		last = sample(last, &status)
		status.Active, status.UDP = d.ConnectionCounts()
		status.Ready, status.Expected = p.ListenerCounts()
		probe, stop := context.WithTimeout(ctx, time.Second)
		status.Redis = d.Limiter.RedisStatus(probe)
		if n, err := p.trafficQueue.PendingItems(probe); err == nil {
			status.Queue = &n
		}
		stop()
		call, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := client.ReportMachine(call, status)
		cancel()
		if err != nil && !failed && ctx.Err() == nil {
			log.Warn("Machine status unavailable; retrying independently")
		}
		failed = err != nil
		tick.Reset(30 * time.Second)
	}
}
