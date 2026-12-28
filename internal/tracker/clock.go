package tracker

import "time"

// taipei is where days begin and end (rule 29). It has had no daylight saving
// time since 1979, so this needs no time zone database.
var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// DayOf is the day in Asia/Taipei at that moment, YYYY-MM-DD.
func DayOf(at time.Time) string { return at.In(taipei).Format(time.DateOnly) }
