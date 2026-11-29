package native

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The zone table in icu_zones.go covers these UTC years.
var (
	icuTableStart = float64(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	icuTableEnd   = float64(time.Date(2041, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
)

// knownTimeZone reports whether the Go port formats zone like ICU: it must be
// in the generated table. Other names, valid or not, are left to Node.
func knownTimeZone(zone string) error {
	if _, ok := icuZones[zone]; !ok {
		return needNode("time zone outside the generated ICU table: " + zone)
	}
	return nil
}

// icuOffset is ICU's UTC offset in minutes for zone at Unix second sec.
func icuOffset(zone string, sec int64) int {
	spans := strings.Split(icuZones[zone].spans, ";")
	offset, _ := strconv.Atoi(spans[0])
	for _, span := range spans[1:] {
		from, value, _ := strings.Cut(span, ":")
		start, _ := strconv.ParseInt(from, 10, 64)
		if sec < start {
			break
		}
		offset, _ = strconv.Atoi(value)
	}
	return offset
}

// formatCutoffLocal is new Intl.DateTimeFormat("en-CA", {timeZone, dateStyle:
// "full", timeStyle: "long"}).format(date) for the generated zones and years.
func formatCutoffLocal(ms float64, zone string) (string, error) {
	if err := knownTimeZone(zone); err != nil {
		return "", err
	}
	if ms < icuTableStart || ms >= icuTableEnd {
		return "", needNode("cutoff outside the generated ICU years")
	}
	sec := int64(ms) / 1000
	offset := icuOffset(zone, sec)
	t := time.UnixMilli(int64(ms)).In(time.FixedZone("", offset*60))
	name, ok := icuZones[zone].names[offset]
	if !ok {
		name = gmtFormat(offset)
	}
	hour := t.Hour() % 12
	if hour == 0 {
		hour = 12
	}
	period := "a.m."
	if t.Hour() >= 12 {
		period = "p.m."
	}
	return fmt.Sprintf("%s, %s %d, %d at %d:%02d:%02d %s %s", t.Weekday(), t.Month(), t.Day(), t.Year(),
		hour, t.Minute(), t.Second(), period, name), nil
}

// gmtFormat is ICU's localized GMT format: GMT, GMT+9, GMT-3:30.
func gmtFormat(minutes int) string {
	if minutes == 0 {
		return "GMT"
	}
	sign := "+"
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("GMT%s%d", sign, minutes/60)
	}
	return fmt.Sprintf("GMT%s%d:%02d", sign, minutes/60, minutes%60)
}
