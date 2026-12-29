package mobile

import (
	"encoding/json"
	"sync"
	"time"
)

const activityRoute = "/v1/session/activity"
const useInterval = 10 * time.Minute

// One counter per login. No input data, persisted queue or heartbeat. The
// next real input checks the interval. Leaving the foreground flushes the
// last interaction even if it falls inside the interval.
type activityMarks struct {
	sync.Mutex
	latest, credited              uint64
	next, lastInput               time.Time
	pending, running, unsupported bool
}

// The server credits receipt time. After an idle interval, reporting an
// old interaction would move the deadline even though nobody used the app.
// Keep wall time so time spent asleep also counts on mobile devices.
func (a *activityMarks) fresh(now time.Time) bool {
	age := now.Sub(a.lastInput)
	return a.latest != a.credited && age >= 0 && age < useInterval
}

// NoteUse and FlushUse return true only to the caller responsible for
// starting DrainUse on a worker thread. They never wait on the network.
func (c *Client) NoteUse(foreground bool) bool {
	return c.scheduleUse(true, foreground)
}
func (c *Client) FlushUse() bool {
	return c.scheduleUse(false, true)
}
func (c *Client) scheduleUse(input, immediate bool) bool {
	if c.Closed() || c.Offline() || c.unverified.Load() {
		return false
	}
	a := &c.use
	a.Lock()
	defer a.Unlock()
	if a.unsupported {
		return false
	}
	now := time.Now()
	if input {
		a.latest++
		a.lastInput = now.Round(0)
	}
	if !a.fresh(now) || (!immediate && now.Before(a.next)) {
		return false
	}
	a.pending = true
	if a.running {
		return false
	}
	a.running = true
	return true
}

// Snapshot before a qualifying request, never on its return. A page turn
// while the response is in flight must remain pending.
func (c *Client) useSnapshot() uint64 {
	a := &c.use
	a.Lock()
	defer a.Unlock()
	return a.latest
}
func (c *Client) creditUse(through uint64) {
	a := &c.use
	a.Lock()
	defer a.Unlock()
	if through > a.credited {
		a.credited = through
		a.next = time.Now().Add(useInterval)
	}
}

func (c *Client) DrainUse() {
	a := &c.use
	for {
		a.Lock()
		if !a.pending || !a.fresh(time.Now()) || c.Closed() || a.unsupported {
			a.pending = false
			a.running = false
			a.Unlock()
			return
		}
		a.pending = false
		through := a.latest
		// Even during an outage, avoid one failed POST per gesture.
		a.next = time.Now().Add(30 * time.Second)
		a.Unlock()
		r, err := c.request(activityRoute, "", "", "", 4096)
		if err == missing {
			a.Lock()
			a.unsupported = true // older server, retry only with a new client
			a.Unlock()
		} else if err == nil {
			var reply struct{ OK bool }
			if json.Unmarshal(r.Data, &reply) == nil && reply.OK {
				c.creditUse(through)
			}
		}
	}
}
