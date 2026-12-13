package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
)

func (c *Controller) SetTrafficQueue(q *trafficqueue.Queue) { c.trafficQueue = q }
func trafficChunk(rows []api.UserTraffic) ([]api.UserTraffic, error) {
	result := make([]api.UserTraffic, 0, min(len(rows), 500))
	var up, down int64
	for _, row := range rows {
		if row.Upload < 0 || row.Download < 0 {
			return nil, fmt.Errorf("negative pending traffic")
		}
		row.Upload = min(row.Upload, (1<<40)-up)
		row.Download = min(row.Download, (1<<40)-down)
		result = append(result, row)
		up += row.Upload
		down += row.Download
		if len(result) == 500 || up == 1<<40 || down == 1<<40 {
			break
		}
	}
	return result, nil
}
func (c *Controller) stagePendingTraffic() error {
	snapshot := c.pendingTraffic()
	for len(snapshot) > 0 {
		rows, err := trafficChunk(snapshot)
		if err != nil {
			return err
		}
		mode := "v1"
		if c.nodeInfo != nil && c.nodeInfo.TrafficTimeVersion == 1 {
			mode = "v1-timed"
		}
		if err = c.trafficQueue.Enqueue(c.Identity(), mode, rows); err != nil {
			return err
		}
		snapshot = c.consumeTraffic(snapshot, rows)
	}
	return nil
}

// Deduct exactly the committed bytes. More may have arrived during a report.
func (c *Controller) deductTraffic(batch []api.UserTraffic) {
	for _, row := range batch {
		rest := c.pending[row.UID]
		rest.Upload -= row.Upload
		rest.Download -= row.Download
		if rest.Upload == 0 && rest.Download == 0 {
			delete(c.pending, row.UID)
		} else {
			c.pending[row.UID] = rest
		}
	}
}

func (c *Controller) consumeTraffic(snapshot, batch []api.UserTraffic) []api.UserTraffic {
	c.deductTraffic(batch)
	return remainingTraffic(snapshot, batch)
}

// Only a batch's last row can be partially consumed by its byte cap.
func remainingTraffic(snapshot, batch []api.UserTraffic) []api.UserTraffic {
	i := len(batch) - 1
	snapshot[i].Upload -= batch[i].Upload
	snapshot[i].Download -= batch[i].Download
	if snapshot[i].Upload == 0 && snapshot[i].Download == 0 {
		return snapshot[i+1:]
	}
	return snapshot[i:]
}
func (c *Controller) flushDurableTraffic(ctx context.Context, transport api.API) error {
	if c.config.DisableUploadTraffic {
		if err := c.trafficQueue.Purge(c.Identity()); err != nil {
			c.storageError = "traffic_queue_write_failed"
			return err
		}
		clear(c.pending)
		c.storageError = ""
		return nil
	}
	stageErr := c.stagePendingTraffic()
	c.storageError = ""
	if stageErr != nil {
		c.storageError = "traffic_queue_write_failed"
	}
	sent := 0
	// The caller budgets three seconds for reports. Keep a second ceiling
	// for fast local panels and shutdown callers without a deadline.
	const maxBatchesPerFlush = 256
	deadline, bounded := ctx.Deadline()
	var lastBatch time.Duration
	for range maxBatchesPerFlush {
		if err := ctx.Err(); err != nil {
			return errors.Join(stageErr, err)
		}
		// Defer the next batch if the previous round trip would no longer fit.
		started := time.Now()
		if bounded && sent > 0 && deadline.Sub(started) <= lastBatch {
			break
		}
		batch, err := c.trafficQueue.Peek(c.Identity())
		if err != nil {
			c.storageError = "traffic_queue_read_failed"
			return errors.Join(stageErr, err)
		}
		if batch == nil {
			break
		}
		if batch.Mode == "v1-timed" {
			client, ok := transport.(api.ManagedTimedTrafficClient)
			if !ok || c.nodeInfo == nil || c.nodeInfo.TrafficTimeVersion != 1 {
				return errors.New("managed timed traffic transport unavailable")
			}
			err = sendWithoutStateLock(c, func() error { return client.ReportTrafficBatchAt(batch.ID, batch.Rows, batch.CreatedAt) })
		} else {
			// Upgrade any pre-v1 queued rows using their original persistent ID.
			err = sendWithoutStateLock(c, func() error { return transport.ReportTrafficBatch(batch.ID, batch.Rows) })
		}
		if err != nil {
			return errors.Join(stageErr, err)
		}
		if err = c.trafficQueue.Ack(c.Identity(), batch.ID); err != nil {
			c.storageError = "traffic_queue_ack_failed"
			return errors.Join(stageErr, err)
		}
		lastBatch = time.Since(started)
		sent++
	}
	// Acknowledgements may have freed enough capacity to save the previously
	// unstaged counters, including during a graceful shutdown.
	if stageErr != nil && sent > 0 {
		stageErr = c.stagePendingTraffic()
		if stageErr == nil {
			c.storageError = ""
		}
	}
	return stageErr
}
