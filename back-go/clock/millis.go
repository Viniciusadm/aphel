package clock

import "time"

func Millis(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05.000Z") }

func Micros(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05.000000Z") }
