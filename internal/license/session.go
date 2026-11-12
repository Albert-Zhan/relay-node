package license

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// Start verifies the code before returning. The returned context is cancelled
// on denial or when the last verified grant reaches its deadline.
func (c *Client) Start(ctx context.Context, code string, panelIPs []netip.Addr) (context.Context, context.CancelFunc, error) {
	if err := ValidateCode(code); err != nil {
		return nil, nil, err
	}
	if len(panelIPs) == 0 || len(panelIPs) > 16 {
		return nil, nil, errors.New("authorization requires 1 to 16 resolved panel IP addresses")
	}
	panelIPs = slices.Clone(panelIPs)
	deadline, err := c.authorize(ctx, code, panelIPs)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	active, cancel := context.WithCancelCause(ctx)
	go c.watch(active, cancel, code, panelIPs, deadline)
	return active, func() { cancel(context.Canceled) }, nil
}

func (c *Client) watch(ctx context.Context, cancel context.CancelCauseFunc, code string, panelIPs []netip.Addr, deadline time.Time) {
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
		next, err := c.authorize(reqCtx, code, panelIPs)
		stop()
		if !deadline.After(time.Now()) {
			cancel(errors.Join(ErrExpired, err))
			return
		}
		if errors.Is(err, ErrExpired) || errors.Is(err, errRevoked) || errors.Is(err, errInvalid) || errors.Is(err, errPanelUnbound) || errors.Is(err, errPanelIP) {
			cancel(err)
			return
		}
		refreshErr = err
		if err == nil {
			deadline = next
		}
	}
}
