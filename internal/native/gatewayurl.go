package native

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The WHATWG URL parser (https://url.spec.whatwg.org/#concept-basic-url-parser),
// as Node's new URL(value) runs it without a base, for the http and https
// schemes the gateway rules accept (user decision D6: Go accepts and
// normalizes exactly the gateway base URLs Node does). Only the parts the
// gateway rules read are kept: whether parsing fails, the scheme, whether
// credentials, a query or a fragment are present, the host and the href. A
// host with a non-ASCII character needs IDNA (UTS #46), which this port does
// not include; it is an unsupported input.

// gatewayURL is the result of parsing a gateway base URL.
type gatewayURL struct {
	failure     bool   // new URL(value) throws
	otherScheme bool   // a scheme other than http or https: not parsed further
	scheme      string // "http" or "https"
	credentials bool   // url.username or url.password is not empty
	search      bool   // url.search is not empty
	hash        bool   // url.hash is not empty
	hostname    string // url.hostname
	href        string // url.href; exact when credentials, search and hash are false
}

// pathPercentEncode reports whether the path percent-encode set holds c: C0
// controls, space, ", #, <, >, ?, ^, `, {, } and everything above ~.
func pathPercentEncode(c byte) bool {
	return c < 0x21 || c > 0x7e || strings.IndexByte("\"#<>?^`{}", c) >= 0
}

// forbiddenDomainCodePoint is the WHATWG forbidden domain code point set for
// ASCII: C0 controls, space, #, %, /, :, <, >, ?, @, [, \, ], ^, | and DEL.
func forbiddenDomainCodePoint(c byte) bool {
	return c < 0x21 || c == 0x7f || strings.IndexByte("#%/:<>?@[\\]^|", c) >= 0
}

// parseGatewayURL runs the basic URL parser on value without a base. The
// error is an unsupported input (a host that needs IDNA).
func parseGatewayURL(value string) (gatewayURL, error) {
	fail := gatewayURL{failure: true}
	// new URL converts its argument to a USVString: each lone surrogate
	// becomes U+FFFD.
	value = usvString(value)
	// Remove leading and trailing C0 control or space, then every tab or
	// newline.
	input := strings.TrimFunc(value, func(r rune) bool { return r <= 0x20 })
	input = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(input)
	// Scheme: an ASCII alpha, then ASCII alphanumerics, +, - or ., then ":".
	colon := -1
	for i := 0; i < len(input); i++ {
		c := input[i]
		alpha := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if c == ':' && i > 0 {
			colon = i
			break
		}
		if ok := alpha || i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'); !ok {
			break
		}
	}
	if colon < 0 {
		return fail, nil // no scheme and no base
	}
	scheme := asciiLower(input[:colon])
	if scheme != "http" && scheme != "https" {
		return gatewayURL{otherScheme: true}, nil
	}
	rest := input[colon+1:]
	// Special authority slashes, then special authority ignore slashes.
	rest = strings.TrimLeft(rest, "/\\")
	// Authority: up to /, \, ? or #.
	end := strings.IndexAny(rest, "/\\?#")
	if end < 0 {
		end = len(rest)
	}
	authority, rest := rest[:end], rest[end:]
	u := gatewayURL{scheme: scheme}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		// Every code point of the credentials becomes part of the username
		// or the password; both stay empty only for "" and ":".
		credentials := authority[:at]
		u.credentials = credentials != "" && credentials != ":"
		authority = authority[at+1:]
	}
	// Host and port: a ":" outside brackets starts the port.
	hostText, portText, hasPort := authority, "", false
	inside := false
	for i := 0; i < len(authority); i++ {
		switch authority[i] {
		case '[':
			inside = true
		case ']':
			inside = false
		case ':':
			if !inside {
				hostText, portText, hasPort = authority[:i], authority[i+1:], true
			}
		}
		if hasPort {
			break
		}
	}
	if hostText == "" {
		return fail, nil
	}
	host, ok, err := parseURLHost(hostText)
	if err != nil {
		return gatewayURL{}, err
	}
	if !ok {
		return fail, nil
	}
	u.hostname = host
	port := ""
	if hasPort && portText != "" {
		n := 0
		for i := 0; i < len(portText); i++ {
			c := portText[i]
			if c < '0' || c > '9' {
				return fail, nil
			}
			n = n*10 + int(c-'0')
			if n > 65535 {
				return fail, nil
			}
		}
		if defaultPort := scheme == "http" && n == 80 || scheme == "https" && n == 443; !defaultPort {
			port = ":" + strconv.Itoa(n)
		}
	}
	// Path: segments up to ? or #, separated by / or \.
	pathText, query, fragment := rest, "", ""
	hasQuery, hasFragment := false, false
	if i := strings.IndexByte(pathText, '#'); i >= 0 {
		pathText, fragment, hasFragment = pathText[:i], pathText[i+1:], true
	}
	if i := strings.IndexByte(pathText, '?'); i >= 0 {
		pathText, query, hasQuery = pathText[:i], pathText[i+1:], true
	}
	if pathText != "" {
		pathText = pathText[1:] // the / or \ that ended the authority
	}
	var segments []string
	parts := splitPath(pathText)
	for i, part := range parts {
		last := i == len(parts)-1
		switch {
		case doubleDotSegment(part):
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
			if last {
				segments = append(segments, "")
			}
		case singleDotSegment(part):
			if last {
				segments = append(segments, "")
			}
		default:
			segments = append(segments, percentEncodePath(part))
		}
	}
	u.search = query != ""
	u.hash = fragment != ""
	href := scheme + "://" + host + port + "/" + strings.Join(segments, "/")
	if hasQuery {
		href += "?" + query
	}
	if hasFragment {
		href += "#" + fragment
	}
	u.href = href
	return u, nil
}

// splitPath splits a path on / and \ and keeps empty segments; "" is one
// empty segment.
func splitPath(path string) []string {
	return strings.Split(strings.ReplaceAll(path, "\\", "/"), "/")
}

// singleDotSegment is "." or "%2e", ignoring ASCII case.
func singleDotSegment(s string) bool {
	return s == "." || asciiLower(s) == "%2e"
}

// doubleDotSegment is "..", ".%2e", "%2e." or "%2e%2e", ignoring ASCII case.
func doubleDotSegment(s string) bool {
	switch asciiLower(s) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

// percentEncodePath encodes the bytes of a path segment in the path
// percent-encode set; "%" itself is kept, as WHATWG does.
func percentEncodePath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; pathPercentEncode(c) {
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)|0x100, 16)[1:]))
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// parseURLHost is the host parser for a special URL: an IPv6 address in
// brackets, or a domain that is percent-decoded, lower-cased, checked for
// forbidden code points and read as an IPv4 address when it ends in a number.
// ok is false where WHATWG returns failure.
func parseURLHost(input string) (host string, ok bool, err error) {
	if strings.HasPrefix(input, "[") {
		if !strings.HasSuffix(input, "]") || len(input) < 2 {
			return "", false, nil
		}
		address, ok := parseIPv6(input[1 : len(input)-1])
		if !ok {
			return "", false, nil
		}
		return "[" + serializeIPv6(address) + "]", true, nil
	}
	decoded := percentDecode(input)
	if !utf8.ValidString(decoded) || strings.ContainsRune(decoded, utf8.RuneError) {
		// UTF-8 decoding puts U+FFFD for bad bytes, and IDNA (UTS #46)
		// disallows U+FFFD: the host fails whatever else it holds.
		return "", false, nil
	}
	for i := 0; i < len(decoded); i++ {
		if decoded[i] >= 0x80 {
			return "", false, unsupported("Unsupported gateway base_url host %s: Workkeel 3 reads ASCII host names only; write an internationalized name in its xn-- form", jsv.Compact(unknownName(input)))
		}
	}
	domain := asciiLower(decoded)
	if domain == "" {
		return "", false, nil
	}
	for i := 0; i < len(domain); i++ {
		if forbiddenDomainCodePoint(domain[i]) {
			return "", false, nil
		}
	}
	if endsInNumber(domain) {
		address, ok := parseIPv4(domain)
		if !ok {
			return "", false, nil
		}
		return strconv.Itoa(int(address>>24)) + "." + strconv.Itoa(int(address>>16&0xff)) + "." +
			strconv.Itoa(int(address>>8&0xff)) + "." + strconv.Itoa(int(address&0xff)), true, nil
	}
	return domain, true, nil
}

// percentDecode replaces each "%" and two hexadecimal digits by that byte.
func percentDecode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b.WriteByte(byte(v))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// endsInNumber is the WHATWG ends-in-a-number checker.
func endsInNumber(domain string) bool {
	parts := strings.Split(domain, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4Number is the WHATWG IPv4 number parser: "0x" for hexadecimal, a
// leading "0" for octal, otherwise decimal. Values past 2^32 are failures
// for every caller, so they are reported as such.
func parseIPv4Number(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	radix := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, radix = s[2:], 16
	case len(s) >= 2 && s[0] == '0':
		s, radix = s[1:], 8
	}
	if s == "" {
		return 0, true
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		d, err := strconv.ParseUint(s[i:i+1], radix, 8)
		if err != nil {
			return 0, false
		}
		if n = n*uint64(radix) + d; n > 1<<32 {
			n = 1<<32 + 1 // too large; keep the digits checking going
		}
	}
	return n, true
}

// parseIPv4 is the WHATWG IPv4 parser.
func parseIPv4(s string) (uint32, bool) {
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return 0, false
	}
	numbers := make([]uint64, len(parts))
	for i, part := range parts {
		n, ok := parseIPv4Number(part)
		if !ok {
			return 0, false
		}
		numbers[i] = n
	}
	for _, n := range numbers[:len(numbers)-1] {
		if n > 255 {
			return 0, false
		}
	}
	last := numbers[len(numbers)-1]
	if last >= 1<<(8*(5-len(numbers))) {
		return 0, false
	}
	address := last
	for i, n := range numbers[:len(numbers)-1] {
		address += n << (8 * (3 - i))
	}
	return uint32(address), true
}

// parseIPv6 is the WHATWG IPv6 parser.
func parseIPv6(s string) ([8]uint16, bool) {
	var address [8]uint16
	pieceIndex, compress := 0, -1
	p := 0
	at := func(i int) int {
		if i < len(s) {
			return int(s[i])
		}
		return -1
	}
	if at(p) == ':' {
		if at(p+1) != ':' {
			return address, false
		}
		p += 2
		pieceIndex++
		compress = pieceIndex
	}
	for at(p) != -1 {
		if pieceIndex == 8 {
			return address, false
		}
		if at(p) == ':' {
			if compress != -1 {
				return address, false
			}
			p++
			pieceIndex++
			compress = pieceIndex
			continue
		}
		value, length := 0, 0
		for length < 4 && at(p) != -1 && isHex(byte(at(p))) {
			d, _ := strconv.ParseUint(s[p:p+1], 16, 8)
			value = value*16 + int(d)
			p++
			length++
		}
		if at(p) == '.' {
			if length == 0 {
				return address, false
			}
			p -= length
			if pieceIndex > 6 {
				return address, false
			}
			numbersSeen := 0
			for at(p) != -1 {
				piece := -1
				if numbersSeen > 0 {
					if at(p) == '.' && numbersSeen < 4 {
						p++
					} else {
						return address, false
					}
				}
				if c := at(p); c < '0' || c > '9' {
					return address, false
				}
				for c := at(p); c >= '0' && c <= '9'; c = at(p) {
					number := c - '0'
					switch piece {
					case -1:
						piece = number
					case 0:
						return address, false
					default:
						piece = piece*10 + number
					}
					if piece > 255 {
						return address, false
					}
					p++
				}
				address[pieceIndex] = address[pieceIndex]*0x100 + uint16(piece)
				numbersSeen++
				if numbersSeen == 2 || numbersSeen == 4 {
					pieceIndex++
				}
			}
			if numbersSeen != 4 {
				return address, false
			}
			break
		} else if at(p) == ':' {
			p++
			if at(p) == -1 {
				return address, false
			}
		} else if at(p) != -1 {
			return address, false
		}
		address[pieceIndex] = uint16(value)
		pieceIndex++
	}
	if compress != -1 {
		swaps := pieceIndex - compress
		pieceIndex = 7
		for pieceIndex != 0 && swaps > 0 {
			address[pieceIndex], address[compress+swaps-1] = address[compress+swaps-1], address[pieceIndex]
			pieceIndex--
			swaps--
		}
	} else if pieceIndex != 8 {
		return address, false
	}
	return address, true
}

// serializeIPv6 is the WHATWG IPv6 serializer: lower-case hexadecimal, the
// first longest run of two or more zero pieces written as "::".
func serializeIPv6(address [8]uint16) string {
	compress, best := -1, 1
	for i := 0; i < 8; {
		if address[i] != 0 {
			i++
			continue
		}
		j := i
		for j < 8 && address[j] == 0 {
			j++
		}
		if j-i > best {
			compress, best = i, j-i
		}
		i = j
	}
	var b strings.Builder
	ignore0 := false
	for i := 0; i < 8; i++ {
		if ignore0 && address[i] == 0 {
			continue
		}
		ignore0 = false
		if compress == i {
			if i == 0 {
				b.WriteString("::")
			} else {
				b.WriteString(":")
			}
			ignore0 = true
			continue
		}
		b.WriteString(strconv.FormatUint(uint64(address[i]), 16))
		if i != 7 {
			b.WriteString(":")
		}
	}
	return b.String()
}

// usvString replaces each lone surrogate of a (WTF-8) string by U+FFFD.
func usvString(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := jsv.DecodeRune(s[i:])
		if r >= 0xd800 && r <= 0xdfff {
			r = utf8.RuneError
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}
