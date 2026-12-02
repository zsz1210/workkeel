package native

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The zone table in icu_zones.go covers these UTC years.
var (
	icuTableStart = float64(time.Date(icuFirstYear, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	icuTableEnd   = float64(time.Date(icuLastYear+1, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
)

// offsetTimeZone is a UTC offset that Intl.DateTimeFormat accepts as a time
// zone ("+09", "+0900", "-05:30", with "−" U+2212 as a minus too).
var offsetTimeZone = regexp.MustCompile(`^[+\-\x{2212}]([01]\d|2[0-3])(:?[0-5]\d)?$`)

// icuZone returns zone's entry in icuZoneSpans. ICU matches time zone IDs
// ignoring ASCII case, and the table holds every ID it accepts.
func icuZone(zone string) (string, bool) {
	i, ok := icuZones[asciiLower(zone)]
	if !ok {
		return "", false
	}
	return icuZoneSpans[i], true
}

// timeZoneSupport checks the --timezone value as reportWindow does with
// Intl.DateTimeFormat. A name ICU rejects is Node's error, "Invalid
// --timezone"; the table holds every ID ICU accepts. A UTC offset, which Intl
// also accepts, is returned as unsupported (Workkeel 3 formats IANA time zone
// IDs only, user decision D6); the caller raises it where Node would go on.
func timeZoneSupport(zone string) (unsupportedZone error, invalid error) {
	if _, ok := icuZone(zone); ok {
		return nil, nil
	}
	if offsetTimeZone.MatchString(zone) {
		return unsupported("Unsupported --timezone %s: Workkeel 3 formats the report in IANA time zones only; use a zone ID such as Etc/GMT-9 or Asia/Tokyo instead of a UTC offset", jsv.Compact(zone)), nil
	}
	return nil, plain("Invalid --timezone")
}

// cutoffYearSupport is the unsupported error for a cutoff outside the years
// of the generated table (user decision D6), or nil.
func cutoffYearSupport(ms float64) error {
	if ms < icuTableStart || ms >= icuTableEnd {
		return unsupported("Unsupported --cutoff %s: Workkeel 3 formats the report cutoff for %d through %d (UTC) only", toISOString(ms), icuFirstYear, icuLastYear)
	}
	return nil
}

// icuSpan is ICU's UTC offset in minutes and printed zone name for the table
// entry spans at Unix second sec.
func icuSpan(spans string, sec int64) (int, string) {
	list := strings.Split(spans, ";")
	current := list[0]
	for _, span := range list[1:] {
		from, value, _ := strings.Cut(span, "@")
		start, _ := strconv.ParseInt(from, 10, 64)
		if sec < start {
			break
		}
		current = value
	}
	value, name, named := strings.Cut(current, "=")
	offset, _ := strconv.Atoi(value)
	if !named {
		name = gmtFormat(offset)
	}
	return offset, name
}

// formatCutoffLocal is new Intl.DateTimeFormat("en-CA", {timeZone, dateStyle:
// "full", timeStyle: "long"}).format(date) for the generated zones and years.
// The caller has checked both (timeZoneSupport, cutoffYearSupport).
func formatCutoffLocal(ms float64, zone string) (string, error) {
	spans, ok := icuZone(zone)
	if !ok {
		return "", plain("Invalid --timezone")
	}
	if err := cutoffYearSupport(ms); err != nil {
		return "", err
	}
	offset, name := icuSpan(spans, int64(math.Floor(ms/1000)))
	t := time.UnixMilli(int64(ms)).In(time.FixedZone("", offset*60))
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
