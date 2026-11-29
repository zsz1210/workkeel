package native

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"
)

// strictISO is the ECMAScript date-time string format as toISOString and
// common callers write it. V8 accepts other forms through its legacy parser;
// those are left to Node (see parseDate).
var strictISO = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{3}))?)?(Z|([+-])(\d{2}):(\d{2}))$`)

func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// parseDate is Date.parse for a string in the strict form above. Any other
// string asks for Node, since V8's fallback parser accepts many forms.
func parseDate(s string) (float64, error) {
	m := strictISO.FindStringSubmatch(s)
	if m == nil {
		return math.NaN(), needNode("date string outside the strict ISO form: " + s)
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	year, month, day, hour, minute := n(1), n(2), n(3), n(4), n(5)
	second, milli := 0, 0
	if m[6] != "" {
		second = n(6)
	}
	if m[7] != "" {
		milli = n(7)
	}
	if month < 1 || month > 12 || day < 1 || day > daysIn(year, month) || hour > 23 || minute > 59 || second > 59 {
		return math.NaN(), needNode("date string out of range: " + s)
	}
	offset := 0
	if m[8] != "Z" {
		oh, om := n(10), n(11)
		if oh > 23 || om > 59 {
			return math.NaN(), needNode("date offset out of range: " + s)
		}
		offset = oh*60 + om
		if m[9] == "-" {
			offset = -offset
		}
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, milli*int(time.Millisecond), time.UTC)
	return float64(t.UnixMilli() - int64(offset)*60000), nil
}

// toISOString is Date.prototype.toISOString for a time value in milliseconds.
func toISOString(ms float64) string {
	t := time.UnixMilli(int64(ms)).UTC()
	year := t.Year()
	var y string
	switch {
	case year >= 0 && year <= 9999:
		y = fmt.Sprintf("%04d", year)
	case year < 0:
		y = fmt.Sprintf("-%06d", -year)
	default:
		y = fmt.Sprintf("+%06d", year)
	}
	return fmt.Sprintf("%s-%02d-%02dT%02d:%02d:%02d.%03dZ", y, int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/1e6)
}

func isoTime(t time.Time) string { return toISOString(float64(t.UnixMilli())) }
