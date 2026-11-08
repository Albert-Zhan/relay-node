package trafficqueue

import (
	"fmt"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func BenchmarkQueueEnqueueBacklog(b *testing.B) {
	for _, n := range []int{0, 10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			q, err := Open(b.TempDir(), 256<<20)
			if err != nil {
				b.Fatal(err)
			}
			defer q.Close()
			if n > 0 {
				raw := []byte(`[{"user_id":1,"u":1,"d":0}]`)
				_, err = q.db.Exec(`WITH RECURSIVE seed(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seed WHERE n<?) INSERT INTO batches(identity,batch_id,mode,payload,bytes,traffic_bytes,created_at) SELECT 'base','batch-'||n,'v1',?,?,1,0 FROM seed`, n, raw, len(raw))
				if err != nil {
					b.Fatal(err)
				}
			}
			rows := []api.UserTraffic{{UID: 1, Upload: 1}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := q.Enqueue("bench", "v1", rows); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if _, err := q.db.Exec("DELETE FROM batches WHERE identity='bench'"); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
