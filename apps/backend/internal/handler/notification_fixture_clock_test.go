package handler

import "time"

var notificationFixtureBase = time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)

func notificationFixtureTime(seconds, nanos int64) time.Time {
	return notificationFixtureBase.Add(time.Duration(seconds)*time.Second + time.Duration(nanos))
}
