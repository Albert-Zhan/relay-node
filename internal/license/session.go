package license

import (
	"context"
	"errors"
	"time"
)

// Start verifies the code before returning. The returned context is cancelled
// on denial or when the last verified grant reaches its deadline.
func (c *Client) Start(ctx context.Context, code string) (context.Context, context.CancelFunc, error) {
	if err := ValidateCode(code); err != nil {
		return nil, nil, err
	}
	deadline, err := c.authorize(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	active, cancel := context.WithCancelCause(ctx)
	go c.watch(active, cancel, code, deadline)
	return active, func() { cancel(context.Canceled) }, nil
}

func (c *Client) watch(ctx context.Context, cancel context.CancelCauseFunc, code string, deadline time.Time) {
	var refreshErr error
	for ctx.Err() == nil {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			cancel(errors.Join(ErrExpired, refreshErr))
			return
		}
		wait := min(time.Minute, remaining/2)
		if refreshErr != nil {
			wait = min(10*time.Second, wait)
		}
		if remaining <= time.Second {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if time.Until(deadline) <= 0 {
			cancel(errors.Join(ErrExpired, refreshErr))
			return
		}
		reqCtx, stop := context.WithDeadline(ctx, deadline)
		next, err := c.authorize(reqCtx, code)
		stop()
		if !deadline.After(time.Now()) {
			cancel(errors.Join(ErrExpired, err))
			return
		}
		if errors.Is(err, ErrExpired) || errors.Is(err, errRevoked) || errors.Is(err, errInvalid) {
			cancel(err)
			return
		}
		refreshErr = err
		if err == nil {
			deadline = next
		}
	}
}
