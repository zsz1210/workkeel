package native

import (
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// sortStrings is Array.prototype.sort() on strings: UTF-16 code unit order.
func sortStrings(list []string) {
	sort.SliceStable(list, func(i, j int) bool { return jsv.Less(list[i], list[j]) })
}

var (
	decimalLiteral = regexp.MustCompile(`^[+-]?(?:(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?|Infinity)$`)
	radixLiteral   = regexp.MustCompile(`^0([xXoObB])([0-9a-zA-Z]+)$`)
)

// toNumber is Number(string): JavaScript ToNumber applied to a string.
func toNumber(s string) float64 {
	t := jsv.Trim(s)
	if t == "" {
		return 0
	}
	if m := radixLiteral.FindStringSubmatch(t); m != nil {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[m[1][0]]
		value := 0.0
		for _, c := range strings.ToLower(m[2]) {
			d, err := strconv.ParseInt(string(c), base, 64)
			if err != nil {
				return math.NaN()
			}
			value = value*float64(base) + float64(d)
		}
		return value
	}
	if !decimalLiteral.MatchString(t) {
		return math.NaN()
	}
	switch t {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil && !strings.Contains(err.Error(), "range") {
		return math.NaN()
	}
	return f
}

// jsRound is Math.round.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

// isDirectory reports whether path is a directory (fs.stat(path).isDirectory()).
func isDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, fsError(err, "stat", path)
	}
	return info.IsDir(), nil
}

// sortStable sorts the indexes in order by less, keeping equal ones in place.
func sortStable(order []int, less func(a, b int) bool) {
	sort.SliceStable(order, func(i, j int) bool { return less(order[i], order[j]) })
}
