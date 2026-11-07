package limiter

import (
	"context"
	"errors"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"golang.org/x/time/rate"
)

func wait(ctx context.Context, n int, buckets []*rate.Limiter) error {
	for _, bucket := range buckets {
		if bucket == nil {
			continue
		}
		remaining := n
		for remaining > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			chunk := min(remaining, bucket.Burst())
			if chunk <= 0 {
				return errors.New("bandwidth limiter has zero burst")
			}
			if err := bucket.WaitN(ctx, chunk); err != nil {
				if chunk > bucket.Burst() {
					continue
				} // A concurrent update shrank the bucket.
				return err
			}
			remaining -= chunk
		}
	}
	return nil
}

type Writer struct {
	writer  buf.Writer
	ctx     context.Context
	cancel  context.CancelFunc
	buckets []*rate.Limiter
}

func NewWriter(ctx context.Context, writer buf.Writer, buckets ...*rate.Limiter) *Writer {
	ctx, cancel := context.WithCancel(ctx)
	return &Writer{writer: writer, ctx: ctx, cancel: cancel, buckets: buckets}
}

func (l *Limiter) RateWriter(writer buf.Writer, bucket *rate.Limiter) buf.Writer {
	return NewWriter(context.Background(), writer, bucket)
}

func (w *Writer) WriteMultiBuffer(mb buf.MultiBuffer) error {
	if err := wait(w.ctx, int(mb.Len()), w.buckets); err != nil {
		buf.ReleaseMulti(mb)
		return err
	}
	return w.writer.WriteMultiBuffer(mb)
}

func (w *Writer) Close() error { w.cancel(); return common.Close(w.writer) }
func (w *Writer) Interrupt()   { w.cancel(); common.Interrupt(w.writer) }

type Reader struct {
	reader  buf.Reader
	ctx     context.Context
	cancel  context.CancelFunc
	buckets []*rate.Limiter
}

func NewReader(ctx context.Context, reader buf.Reader, buckets ...*rate.Limiter) *Reader {
	ctx, cancel := context.WithCancel(ctx)
	return &Reader{reader: reader, ctx: ctx, cancel: cancel, buckets: buckets}
}

func (r *Reader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	mb, err := r.reader.ReadMultiBuffer()
	return r.limit(mb, err)
}

func (r *Reader) ReadMultiBufferTimeout(timeout time.Duration) (buf.MultiBuffer, error) {
	if reader, ok := r.reader.(buf.TimeoutReader); ok {
		mb, err := reader.ReadMultiBufferTimeout(timeout)
		return r.limit(mb, err)
	}
	return r.ReadMultiBuffer()
}

func (r *Reader) limit(mb buf.MultiBuffer, readErr error) (buf.MultiBuffer, error) {
	if err := wait(r.ctx, int(mb.Len()), r.buckets); err != nil {
		buf.ReleaseMulti(mb)
		return nil, err
	}
	return mb, readErr
}

func (r *Reader) Close() error { r.cancel(); return common.Close(r.reader) }
func (r *Reader) Interrupt()   { r.cancel(); common.Interrupt(r.reader) }
