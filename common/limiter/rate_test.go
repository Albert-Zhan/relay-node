package limiter

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestUnlimitedBucketRetainsDynamicUpdatesAndCancellation(t *testing.T) {
	bucket := newBucket(0)
	buckets := []*rate.Limiter{bucket}
	if err := wait(context.Background(), 1024, buckets); err != nil {
		t.Fatal(err)
	}
	setBucket(bucket, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if wait(ctx, 2, buckets) == nil {
		t.Fatal("existing connection bypassed updated limit")
	}
	setBucket(bucket, 0)
	if err := wait(context.Background(), 1024, buckets); err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if err := wait(canceled, 1024, buckets); !errors.Is(err, context.Canceled) {
		t.Fatal("unlimited path ignored cancellation", err)
	}
}

func BenchmarkUnlimitedWait(b *testing.B) {
	ctx := context.Background()
	buckets := []*rate.Limiter{newBucket(0), newBucket(0)}
	b.ReportAllocs()
	b.SetBytes(2048)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := wait(ctx, 2048, buckets); err != nil {
			b.Fatal(err)
		}
	}
}
