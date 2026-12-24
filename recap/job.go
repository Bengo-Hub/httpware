package recap

import "time"

// NeedsCompute tells a scheduled job whether a stored snapshot must be computed again:
// a missing snapshot, a running year whose snapshot is older than every, or a year that has
// ended while its stored snapshot was still provisional. A final snapshot of a final year
// is never recomputed by the job (an owner refresh still can).
func NeedsCompute(stored *Recap, w Window, now time.Time, every time.Duration) bool {
	if stored == nil {
		return true
	}
	if w.Final {
		return !stored.Final
	}
	return now.Sub(stored.ComputedAt) >= every
}

// RefreshAllowed reports whether an owner may ask for a recompute now, and if not, how long
// to wait, so a refresh button can never hammer the database.
func RefreshAllowed(lastComputed time.Time, s Settings, now time.Time) (bool, time.Duration) {
	next := lastComputed.Add(s.RefreshCooldown())
	if lastComputed.IsZero() || !now.Before(next) {
		return true, 0
	}
	return false, next.Sub(now)
}
