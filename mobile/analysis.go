package mobile

// Older servers only expose the analysis role. A decision attached to
// this job takes precedence, including an explicit refusal for a manager.
func canAnalyze(b, mate edition, action string, manager bool) bool {
	if !manager && (b.Visibility == "private" || mate.Visibility == "private") {
		return false
	}
	if action == "cancel" {
		j := b.Analysis
		if !j.accepts(action) {
			return false
		}
		if j.CanCancel != nil {
			return *j.CanCancel
		}
		return manager
	}
	return manager || action == "start" || action == "again"
}

func (j *job) accepts(action string) bool {
	if j == nil {
		return action == "start"
	}
	switch action {
	case "start":
		return j.State == "canceled"
	case "again":
		return j.State == "failed" || j.State == "canceled" || j.State == "complete"
	case "cancel":
		return j.State == "requested" || j.State == "queued" || j.State == "running" || j.State == "paused"
	case "approve":
		return j.State == "requested"
	case "pause":
		return j.State == "queued" || j.State == "running"
	case "resume":
		return j.State == "paused"
	case "retry":
		return j.State == "failed" && j.Cause != "mismatch"
	}
	return false
}

func (j *job) matches(id string, revision int64) bool {
	if j == nil {
		return id == "" && revision == 0
	}
	return id != "" && j.ID == id && revision >= 0 && j.Revision == revision
}

// AnalysisAction binds a displayed control to the job it described. Activity
// can outlive both the book's latest job and the viewer's right to cancel it.
func (c *Client) AnalysisAction(id, action, jobID string, revision int64) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Offline() {
		return onlineOnly
	}
	if c.Closed() {
		return expired
	}
	if c.stale.Load() || c.AccessChanged() {
		return conflict
	}
	b, ok := c.item(id)
	mate, paired := c.item(b.Pair)
	if !ok || !paired || mate.Pair != id || mate.Kind == b.Kind || !b.Analysis.matches(jobID, revision) || !b.Analysis.accepts(action) {
		return conflict
	}
	c.mu.RLock()
	manager := c.shelf.Analyze
	c.mu.RUnlock()
	if !canAnalyze(b, mate, action, manager) {
		return denied
	}
	// Poll only the job and timing data. A fresh catalog here would replace
	// the playhead and silently promote a stale position revision.
	if err := c.updateJob(b); err != nil {
		return err
	}
	fresh, ok := c.item(id)
	if !ok || !fresh.Analysis.matches(jobID, revision) || !fresh.Analysis.accepts(action) {
		return conflict
	}
	return c.change(id, "analysis", action, 0, 0, 0)
}
