package native

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// isoDate is the ISO 8601 subset Workkeel 3 reads: the ECMAScript date time
// string format (YYYY, YYYY-MM or YYYY-MM-DD, or an expanded year ±YYYYYY,
// optionally followed by THH:MM, THH:MM:SS or THH:MM:SS.fraction and then Z,
// ±HH:MM or nothing) with the variants V8's Date.parse also reads with the
// same meaning: a lower-case t or z, a fraction of any length (read to
// milliseconds as V8 does, see fractionMillis) and an offset without a colon
// (±HHMM). Every string of this
// form that V8 accepts gets V8's time value; see parseDate.
var isoDate = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})(?:-(\d{2}))?)?(?:[Tt](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?([Zz]|([+-])(\d{2}):?(\d{2}))?)?$`)

// maxTime is the largest time value in milliseconds (ECMAScript TimeClip).
const maxTime = 8.64e15

func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// parseDate is Date.parse for an ISO 8601 date (isoDate). A date-only form is
// UTC; a date-time without an offset is local time, resolved as ECMAScript
// does (a repeated wall time is the earlier instant, a skipped one uses the
// offset before the change) with ICU's offsets from the zone table, so only
// for a local time zone the table covers and a written year from 2020
// through 2050 (see localTimeToUTC). Any other string, and an ISO-shaped string that
// Date.parse rejects (month 13, February 30, 24:01, a time outside the
// ECMAScript range), is an explicit error: Workkeel 3 does not reproduce
// V8's fallback parser for other date forms (user decision D6).
func parseDate(s string) (float64, error) {
	m := isoDate.FindStringSubmatch(s)
	if m == nil || m[1] == "-000000" {
		return math.NaN(), unsupportedDate(s)
	}
	n := func(i, otherwise int) int {
		if m[i] == "" {
			return otherwise
		}
		v, _ := strconv.Atoi(m[i])
		return v
	}
	year, month, day := n(1, 0), n(2, 1), n(3, 1)
	hour, minute, second := n(4, 0), n(5, 0), n(6, 0)
	milli := 0
	if f := m[7]; f != "" {
		milli = fractionMillis(f)
	}
	if month < 1 || month > 12 || day < 1 || day > daysIn(year, month) || minute > 59 || second > 59 {
		return math.NaN(), unsupportedDate(s)
	}
	// 24:00, 24:00:00 and 24:00:00.000… are the end of the day.
	if hour > 24 || hour == 24 && (minute != 0 || second != 0 || strings.Trim(m[7], "0") != "") {
		return math.NaN(), unsupportedDate(s)
	}
	local := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC).UnixMilli() +
		int64(hour)*3600000 + int64(minute)*60000 + int64(second)*1000 + int64(milli)
	var at int64
	switch {
	case m[4] == "":
		at = local
	case m[8] == "":
		ok := year >= icuFirstYear && year <= icuLastYear
		if ok {
			at, ok = localTimeToUTC(local)
		}
		if !ok {
			return math.NaN(), unsupported("Unsupported date %s: Workkeel 3 reads a date and time without Z or an offset only from 2020 through 2050 and in a local time zone set by its ID (TZ or /etc/localtime); add Z or an offset", jsv.Compact(unknownName(s)))
		}
	case m[8] == "Z" || m[8] == "z":
		at = local
	default:
		oh, om := n(10, 0), n(11, 0)
		if oh > 23 || om > 59 {
			return math.NaN(), unsupportedDate(s)
		}
		offset := int64(oh*60+om) * 60000
		if m[9] == "-" {
			offset = -offset
		}
		at = local - offset
	}
	if math.Abs(float64(at)) > maxTime {
		return math.NaN(), unsupportedDate(s)
	}
	return float64(at), nil
}

// fractionMillis is V8's DateParser::ReadMilliseconds for the digits after
// the decimal point. V8's scanner skips leading zeros and keeps the first 9
// significant digits as the value, and the token's length counts every digit;
// ReadMilliseconds then scales the value to three digits by that length,
// capped at 9. Up to 9 digits this is the first three digits; past that,
// leading zeros shift it (".0147228600" is 147 ms).
func fractionMillis(digits string) int {
	significant := strings.TrimLeft(digits, "0")
	if len(significant) > 9 {
		significant = significant[:9]
	}
	value := 0
	if significant != "" {
		value, _ = strconv.Atoi(significant)
	}
	length := len(digits)
	switch {
	case length == 1:
		return value * 100
	case length == 2:
		return value * 10
	case length > 3:
		if length > 9 {
			length = 9
		}
		for ; length > 3; length-- {
			value /= 10
		}
	}
	return value
}

// unsupportedDate is the error for a date parseDate does not read.
func unsupportedDate(s string) error {
	return unsupported("Unsupported date %s: Workkeel 3 reads ISO 8601 dates only, such as 2026-11-30 or 2026-11-30T09:00:00.000Z", jsv.Compact(unknownName(s)))
}

// localZoneSpans is the icuZoneSpans entry of the process time zone as V8
// resolves it through ICU: TZ when it is set (a leading ":" ignored), else
// the zone the /etc/localtime link names. ok is false when the zone is not
// one whose local times V8 reads with ICU's offsets (icuLocalZones): another
// spelling, an ID V8 hands to the C library such as "JST", a POSIX rule such
// as "UTC+9", an empty TZ or an /etc/localtime that is not a link into a
// zoneinfo directory. V8 then uses rules this port does not have.
func localZoneSpans() (spans string, ok bool) {
	name, set := lookupEnv("TZ")
	if set {
		name = strings.TrimPrefix(name, ":")
	} else {
		target, err := os.Readlink("/etc/localtime")
		if err != nil {
			return "", false
		}
		i := strings.LastIndex(target, "zoneinfo/")
		if i < 0 {
			return "", false
		}
		name = target[i+len("zoneinfo/"):]
	}
	if !icuLocalZones[name] {
		return "", false
	}
	return icuZone(name)
}

// localTimeToUTC is UTC(t) in ECMAScript for a local wall time given as
// milliseconds, with ICU's offsets of the process time zone: among the
// instants whose local time is t the earliest, and for a time skipped by a
// change of offset, t with the offset before it. Offsets change at most once
// within a day around t. ok is false outside the zone table (see
// localZoneSpans); the caller limits the year (the spans reach a week past
// both ends of the covered years).
func localTimeToUTC(local int64) (int64, bool) {
	spans, ok := localZoneSpans()
	if !ok {
		return 0, false
	}
	offsetAt := func(t int64) int64 {
		offset, _ := icuSpan(spans, int64(math.Floor(float64(t)/1000)))
		return int64(offset) * 60000
	}
	before, after := offsetAt(local-86400000), offsetAt(local+86400000)
	found := false
	var best int64
	for _, offset := range []int64{before, after} {
		if at := local - offset; offsetAt(at) == offset && (!found || at < best) {
			best, found = at, true
		}
	}
	if found {
		return best, true
	}
	return local - before, true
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
