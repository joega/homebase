package today

import "time"

// HouseholdSnapshot describes a passive database read. Its short local lifetime
// prevents saved pages from promising current household state indefinitely.
func HouseholdSnapshot(source string, readAt time.Time, timezone string, hasData bool) Snapshot {
	zone, e := time.LoadLocation(timezone)
	if e != nil {
		return Snapshot{State: Unavailable}
	}
	local := readAt.In(zone)
	midnight := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, zone)
	expires := readAt.Add(5 * time.Minute)
	if midnight.Before(expires) {
		expires = midnight
	}
	fresh := readAt.Add(time.Minute)
	if !fresh.Before(expires) {
		fresh = readAt.Add(expires.Sub(readAt) / 2)
	}
	state := Empty
	if hasData {
		state = Ready
	}
	return Snapshot{State: state, Source: source, ObservedAt: readAt, FreshUntil: fresh, ExpiresAt: expires}
}
