package sdkgo

import (
	"fmt"
	"os"
	"time"
)

func (c *Client) worker() {
	defer c.wg.Done()

	var batch []*logEvent
	ticker := time.NewTicker(c.cfg.FlushInterval)
	defer ticker.Stop()

	for {
		select {
		case event := <-c.ch:
			batch = append(batch, event)
			if len(batch) >= c.cfg.BatchSize {
				c.flush(batch)
				batch = batch[:0]
			}

		case <-ticker.C:
			if len(batch) > 0 {
				c.flush(batch)
				batch = batch[:0]
			}

		case <-c.done:
			c.drain(batch)
			return
		}
	}
}

// drain sends the pending batch and every event still buffered in the
// channel, at most BatchSize events per request so the API's per-request
// limit is never exceeded. It stops early if the client context is cancelled.
func (c *Client) drain(batch []*logEvent) {
	for {
	fill:
		for len(batch) < c.cfg.BatchSize {
			select {
			case e := <-c.ch:
				batch = append(batch, e)
			default:
				break fill
			}
		}
		if len(batch) == 0 || c.ctx.Err() != nil {
			return
		}
		c.flush(batch)
		batch = batch[:0]
	}
}

func (c *Client) flush(batch []*logEvent) {
	if err := c.sender.send(c.ctx, batch); err != nil {
		fmt.Fprintf(os.Stderr, "logstorm: flush failed: %v\n", err)
	}
}
