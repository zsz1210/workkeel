package jsv

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrSyntax is returned for text JSON.parse rejects.
var ErrSyntax = errors.New("invalid JSON")

// MaxDepth is the deepest nesting of arrays and objects Parse accepts. JSON.parse
// itself has no limit, but the recursive functions Node then runs on the value
// (JSON.stringify, structuredClone, schema validation, the Workkeel helpers)
// overflow the stack at a few thousand levels, depending on the caller. 256 is
// far below that and far above any record a Workkeel writer produces.
const MaxDepth = 256

// ErrTooDeep is returned for text that opens more than MaxDepth nested arrays
// and objects before any syntax error. The caller stops on such input.
var ErrTooDeep = errors.New("JSON nesting deeper than 256")

// Parse is JSON.parse. Duplicate keys keep their first position and last
// value, as in JavaScript. Text nested deeper than MaxDepth returns
// ErrTooDeep.
func Parse(text string) (Value, error) {
	p := &parser{s: text}
	p.space()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i != len(p.s) {
		return nil, ErrSyntax
	}
	return v, nil
}

// Deep stands for an array or object nested deeper than MaxDepth in text
// read by ParseNested; Text is its JSON text. It is truthy and never
// strictly equal to anything. A caller must not read into it, stringify it
// or compare it structurally as a value (see ContainsDeep); String reads its
// text without recursion.
type Deep struct {
	Text string
}

// ErrNoPrimitive stands for the TypeError String() throws for an object with
// its own toString key ("Cannot convert object to primitive value"): JSON
// holds no function, so ToPrimitive finds none.
var ErrNoPrimitive = errors.New("object without a primitive value")

// String is String(value) for the deep value, computed over its text with an
// explicit stack: Array.prototype.join converts the items in order (null as
// "", nested arrays joined, an object as "[object Object]"), and an object
// with its own toString key is ErrNoPrimitive. Node recurses here and its
// stack overflows at a few thousand levels; this has no depth limit.
func (d *Deep) String() (string, error) {
	p := &parser{s: d.Text}
	var b strings.Builder
	var stack []byte
	for {
		p.space()
		if p.i >= len(p.s) {
			return b.String(), nil
		}
		switch p.s[p.i] {
		case '[':
			p.i++
			stack = append(stack, '[')
		case ']':
			p.i++
			stack = stack[:len(stack)-1]
		case ',':
			p.i++
			b.WriteByte(',')
		case '{':
			own, err := p.objectHasKey("toString")
			if err != nil {
				return "", err
			}
			if own {
				return "", ErrNoPrimitive
			}
			b.WriteString("[object Object]")
		case '"':
			v, err := p.str()
			if err != nil {
				return "", err
			}
			b.WriteString(v)
		case 'n':
			if _, err := p.word("null", nil); err != nil {
				return "", err
			}
		case 't':
			if _, err := p.word("true", true); err != nil {
				return "", err
			}
			b.WriteString("true")
		case 'f':
			if _, err := p.word("false", false); err != nil {
				return "", err
			}
			b.WriteString("false")
		default:
			v, err := p.number()
			if err != nil {
				return "", err
			}
			b.WriteString(NumberString(v.(float64)))
		}
		if len(stack) == 0 && p.i >= len(p.s) {
			return b.String(), nil
		}
	}
}

// objectHasKey reads the object at p.i, which is valid JSON, and reports
// whether one of its own keys is key; its values are skipped without
// recursion.
func (p *parser) objectHasKey(key string) (bool, error) {
	p.i++
	found := false
	for {
		p.space()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return found, nil
		}
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		k, err := p.str()
		if err != nil {
			return false, err
		}
		found = found || k == key
		p.space()
		p.i++ // ':'
		p.space()
		if p.i < len(p.s) && (p.s[p.i] == '[' || p.s[p.i] == '{') {
			if _, err := p.skipNested(); err != nil {
				return false, err
			}
		} else if _, err := p.value(); err != nil {
			return false, err
		}
	}
}

// ParseNested is JSON.parse like Parse, except that a well-formed array or
// object nested deeper than MaxDepth is validated without recursion and
// returned as a *Deep in its place, so a caller can look at the shallow
// part of the value. Any syntax error anywhere is ErrSyntax.
func ParseNested(text string) (Value, error) {
	p := &parser{s: text, nested: true}
	p.space()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i != len(p.s) {
		return nil, ErrSyntax
	}
	return v, nil
}

// ContainsDeep reports whether v holds a *Deep at any level.
func ContainsDeep(v Value) bool {
	switch x := v.(type) {
	case *Deep:
		return true
	case *Object:
		for _, k := range x.keys {
			if ContainsDeep(x.m[k]) {
				return true
			}
		}
	case []Value:
		for _, e := range x {
			if ContainsDeep(e) {
				return true
			}
		}
	}
	return false
}

type parser struct {
	s      string
	i      int
	depth  int
	nested bool
}

// skipNested validates the array or object at p.i, nested below p.depth,
// with an explicit stack, moves past it and returns it as a *Deep.
func (p *parser) skipNested() (*Deep, error) {
	start := p.i
	var stack []byte
	const (
		needValue = iota
		needKey
		afterValue
	)
	state, allowClose := needValue, false
	for {
		p.space()
		if state == afterValue && len(stack) == 0 {
			return &Deep{Text: p.s[start:p.i]}, nil
		}
		if p.i >= len(p.s) {
			return nil, ErrSyntax
		}
		c := p.s[p.i]
		switch state {
		case needValue:
			switch {
			case allowClose && c == ']':
				p.i++
				stack = stack[:len(stack)-1]
				state = afterValue
			case c == '[':
				p.i++
				stack = append(stack, '[')
				allowClose = true
			case c == '{':
				p.i++
				stack = append(stack, '{')
				state, allowClose = needKey, true
			case c == '"':
				if _, err := p.str(); err != nil {
					return nil, err
				}
				state = afterValue
			case c == 't' || c == 'f' || c == 'n':
				w := map[byte]string{'t': "true", 'f': "false", 'n': "null"}[c]
				if _, err := p.word(w, nil); err != nil {
					return nil, err
				}
				state = afterValue
			case c == '-' || c >= '0' && c <= '9':
				if _, err := p.number(); err != nil {
					return nil, err
				}
				state = afterValue
			default:
				return nil, ErrSyntax
			}
		case needKey:
			switch {
			case allowClose && c == '}':
				p.i++
				stack = stack[:len(stack)-1]
				state = afterValue
			case c == '"':
				if _, err := p.str(); err != nil {
					return nil, err
				}
				p.space()
				if p.i >= len(p.s) || p.s[p.i] != ':' {
					return nil, ErrSyntax
				}
				p.i++
				state, allowClose = needValue, false
			default:
				return nil, ErrSyntax
			}
		default: // afterValue inside a container
			top := stack[len(stack)-1]
			switch {
			case c == ',':
				p.i++
				state, allowClose = needValue, false
				if top == '{' {
					state = needKey
				}
			case c == ']' && top == '[' || c == '}' && top == '{':
				p.i++
				stack = stack[:len(stack)-1]
			default:
				return nil, ErrSyntax
			}
		}
	}
}

func (p *parser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() (Value, error) {
	if p.i >= len(p.s) {
		return nil, ErrSyntax
	}
	switch c := p.s[p.i]; {
	case c == '{':
		if p.depth++; p.depth > MaxDepth {
			p.depth--
			if p.nested {
				return p.skipNested()
			}
			return nil, ErrTooDeep
		}
		defer func() { p.depth-- }()
		p.i++
		o := NewObject()
		p.space()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return o, nil
		}
		for {
			p.space()
			if p.i >= len(p.s) || p.s[p.i] != '"' {
				return nil, ErrSyntax
			}
			k, err := p.str()
			if err != nil {
				return nil, err
			}
			p.space()
			if p.i >= len(p.s) || p.s[p.i] != ':' {
				return nil, ErrSyntax
			}
			p.i++
			p.space()
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			o.Set(k, v)
			p.space()
			if p.i >= len(p.s) {
				return nil, ErrSyntax
			}
			if p.s[p.i] == ',' {
				p.i++
				continue
			}
			if p.s[p.i] == '}' {
				p.i++
				return o, nil
			}
			return nil, ErrSyntax
		}
	case c == '[':
		if p.depth++; p.depth > MaxDepth {
			p.depth--
			if p.nested {
				return p.skipNested()
			}
			return nil, ErrTooDeep
		}
		defer func() { p.depth-- }()
		p.i++
		a := []Value{}
		p.space()
		if p.i < len(p.s) && p.s[p.i] == ']' {
			p.i++
			return a, nil
		}
		for {
			p.space()
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			a = append(a, v)
			p.space()
			if p.i >= len(p.s) {
				return nil, ErrSyntax
			}
			if p.s[p.i] == ',' {
				p.i++
				continue
			}
			if p.s[p.i] == ']' {
				p.i++
				return a, nil
			}
			return nil, ErrSyntax
		}
	case c == '"':
		return p.str()
	case c == 't':
		return p.word("true", true)
	case c == 'f':
		return p.word("false", false)
	case c == 'n':
		return p.word("null", nil)
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return nil, ErrSyntax
}

func (p *parser) word(w string, v Value) (Value, error) {
	if strings.HasPrefix(p.s[p.i:], w) {
		p.i += len(w)
		return v, nil
	}
	return nil, ErrSyntax
}

func (p *parser) number() (Value, error) {
	start := p.i
	if p.s[p.i] == '-' {
		p.i++
	}
	digits := func() int {
		n := 0
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			n++
		}
		return n
	}
	if p.i < len(p.s) && p.s[p.i] == '0' {
		p.i++
	} else if digits() == 0 {
		return nil, ErrSyntax
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if digits() == 0 {
			return nil, ErrSyntax
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return nil, ErrSyntax
		}
	}
	f, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil {
		var numErr *strconv.NumError
		if !errors.As(err, &numErr) || numErr.Err != strconv.ErrRange {
			return nil, ErrSyntax
		}
	}
	return f, nil
}

func hex4(s string) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	n, err := strconv.ParseUint(s[:4], 16, 32)
	if err != nil {
		return 0, false
	}
	return rune(n), true
}

func (p *parser) str() (string, error) {
	p.i++ // opening quote
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return "", ErrSyntax
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return b.String(), nil
		case c < 0x20:
			return "", ErrSyntax
		case c == '\\':
			p.i++
			if p.i >= len(p.s) {
				return "", ErrSyntax
			}
			e := p.s[p.i]
			p.i++
			switch e {
			case '"', '\\', '/':
				b.WriteByte(e)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				r, ok := hex4(p.s[p.i:])
				if !ok {
					return "", ErrSyntax
				}
				p.i += 4
				if r >= 0xD800 && r < 0xDC00 && strings.HasPrefix(p.s[p.i:], "\\u") {
					if lo, ok := hex4(p.s[p.i+2:]); ok && lo >= 0xDC00 && lo < 0xE000 {
						p.i += 6
						b.WriteRune(0x10000 + (r-0xD800)<<10 + (lo - 0xDC00))
						continue
					}
				}
				writeWTF8(&b, r)
			default:
				return "", ErrSyntax
			}
		default:
			r, size := utf8.DecodeRuneInString(p.s[p.i:])
			b.WriteString(p.s[p.i : p.i+size])
			_ = r
			p.i += size
		}
	}
}

// writeWTF8 writes r, encoding a lone surrogate as its 3-byte form.
func writeWTF8(b *strings.Builder, r rune) {
	if r >= 0xD800 && r < 0xE000 {
		b.WriteByte(byte(0xE0 | r>>12))
		b.WriteByte(byte(0x80 | (r>>6)&0x3F))
		b.WriteByte(byte(0x80 | r&0x3F))
		return
	}
	b.WriteRune(r)
}

// DecodeRune decodes one code point of a WTF-8 string, returning a lone
// surrogate as itself. Invalid bytes decode as U+FFFD of size 1.
func DecodeRune(s string) (rune, int) {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF && s[2]&0xC0 == 0x80 {
		return rune(s[0]&0x0F)<<12 | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}

// Stringify is JSON.stringify(v, null, 2).
func Stringify(v Value) string {
	var b strings.Builder
	write(&b, v, "  ", "")
	return b.String()
}

// Compact is JSON.stringify(v).
func Compact(v Value) string {
	var b strings.Builder
	write(&b, v, "", "")
	return b.String()
}

// FormatJSON is formatJson in the Workkeel 2.x module files: JSON.stringify(v,
// null, 2) + "\n".
func FormatJSON(v Value) string { return Stringify(v) + "\n" }

func write(b *strings.Builder, v Value, gap, indent string) {
	switch x := v.(type) {
	case nil, undefinedType:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case float64:
		b.WriteString(NumberString(x))
	case string:
		Quote(b, x)
	case *Object:
		inner := indent + gap
		n := 0
		for _, k := range x.Keys() {
			val := x.m[k]
			if IsUndefined(val) {
				continue
			}
			if n == 0 {
				b.WriteByte('{')
			} else {
				b.WriteByte(',')
			}
			if gap != "" {
				b.WriteByte('\n')
				b.WriteString(inner)
			}
			Quote(b, k)
			b.WriteByte(':')
			if gap != "" {
				b.WriteByte(' ')
			}
			write(b, val, gap, inner)
			n++
		}
		if n == 0 {
			b.WriteString("{}")
			return
		}
		if gap != "" {
			b.WriteByte('\n')
			b.WriteString(indent)
		}
		b.WriteByte('}')
	case []Value:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		inner := indent + gap
		b.WriteByte('[')
		for i, val := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if gap != "" {
				b.WriteByte('\n')
				b.WriteString(inner)
			}
			write(b, val, gap, inner)
		}
		if gap != "" {
			b.WriteByte('\n')
			b.WriteString(indent)
		}
		b.WriteByte(']')
	default:
		panic("jsv: unsupported value type")
	}
}

// Quote writes s as JSON.stringify writes a string.
func Quote(b *strings.Builder, s string) {
	const hexdigits = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if c < 0x20 {
					b.WriteString(`\u00`)
					b.WriteByte(hexdigits[c>>4])
					b.WriteByte(hexdigits[c&0xF])
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := DecodeRune(s[i:])
		if r >= 0xD800 && r < 0xE000 {
			b.WriteString(`\u`)
			for shift := 12; shift >= 0; shift -= 4 {
				b.WriteByte(hexdigits[(r>>uint(shift))&0xF])
			}
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
}

// QuoteString is JSON.stringify(s) for a string.
func QuoteString(s string) string {
	var b strings.Builder
	Quote(&b, s)
	return b.String()
}

// NumberString is JavaScript Number::toString for a double.
func NumberString(f float64) string {
	if f != f || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0"
	}
	sign := ""
	if f < 0 {
		sign = "-"
		f = -f
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±xx
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	k := len(digits)
	n := x + 1
	var out string
	switch {
	case k <= n && n <= 21:
		out = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		out = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		out = "0." + strings.Repeat("0", -n) + digits
	default:
		es := "+"
		if n-1 < 0 {
			es = "-"
		}
		ev := n - 1
		if ev < 0 {
			ev = -ev
		}
		if k == 1 {
			out = digits + "e" + es + strconv.Itoa(ev)
		} else {
			out = digits[:1] + "." + digits[1:] + "e" + es + strconv.Itoa(ev)
		}
	}
	return sign + out
}
