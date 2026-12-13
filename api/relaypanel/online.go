package relaypanel

import (
	"cmp"
	"errors"
	"slices"
	"sort"

	"github.com/Albert-Zhan/relay-node/api"
)

const onlineBatchSize = 1000

func compareOnline(a, b api.OnlineUser) int {
	if order := cmp.Compare(a.UID, b.UID); order != 0 {
		return order
	}
	return cmp.Compare(a.IP, b.IP)
}

// Online state is ephemeral. Keep only the last acknowledged position, shared
// by request-context copies, so a short report budget cannot starve later rows.
func (c *APIClient) reportOnline(input *[]api.OnlineUser) error {
	if input == nil {
		return errors.New("online user list is nil")
	}
	c.state.onlineMu.Lock()
	defer c.state.onlineMu.Unlock()
	if len(*input) == 0 {
		if err := c.reportOnlineBatch(nil); err != nil {
			return err
		}
		c.state.onlineAfter = nil
		return nil
	}
	// The limiter already returns an ordered snapshot. Only copy and sort
	// when a different caller supplies rows out of order.
	rows := *input
	if !slices.IsSortedFunc(rows, compareOnline) {
		rows = slices.Clone(rows)
		slices.SortFunc(rows, compareOnline)
	}
	start := 0
	if after := c.state.onlineAfter; after != nil {
		start = sort.Search(len(rows), func(i int) bool { return compareOnline(rows[i], *after) > 0 })
		if start == len(rows) {
			start = 0
		}
	}
	for remaining := len(rows); remaining > 0; {
		if err := c.requestContext().Err(); err != nil {
			return err
		}
		end := min(start+onlineBatchSize, start+remaining, len(rows))
		if err := c.reportOnlineBatch(rows[start:end]); err != nil {
			return err
		}
		last := rows[end-1]
		c.state.onlineAfter = &last
		remaining -= end - start
		start = end % len(rows)
	}
	c.state.onlineAfter = nil
	return nil
}

func (c *APIClient) reportOnlineBatch(rows []api.OnlineUser) error {
	return c.report("/api/node/v1/online", rows)
}
