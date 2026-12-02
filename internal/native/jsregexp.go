package native

import "errors"

// jsRegexp runs the JavaScript regular expressions picomatch builds for the
// supported risk_paths grammar, without flags: anchors ^ and $, groups (...),
// (?:...), lookaheads (?=...) and (?!...), alternation, ".", the class
// [^/], identity escapes of non-word characters, literal code units and the
// quantifiers *, +, ?, {n}, {n,} and {n,m} (greedy or lazy). Input and pattern
// are UTF-16 code units, as JavaScript compares them; "." matches any unit
// except the line terminators \n, \r, U+2028 and U+2029.
//
// The answer is only whether the whole pattern matches from position 0, so
// greedy and lazy quantifiers are the same, and a backtracking search that
// never revisits a (instruction, position) pair is complete and runs in time
// proportional to instructions times input length.
type jsRegexp struct {
	prog []rxInst
}

type rxOp uint8

const (
	rxUnit  rxOp = iota // one code unit accepted by the class
	rxSplit             // continue at x and at y
	rxJmp               // continue at x
	rxBol               // position 0
	rxEol               // end of input
	rxLook              // lookahead sub, negated when neg
	rxMatch
)

type rxClass struct {
	negate bool
	dot    bool // "."
	units  []uint16
}

func (c *rxClass) accepts(u uint16) bool {
	if c.dot {
		return u != '\n' && u != '\r' && u != 0x2028 && u != 0x2029
	}
	for _, v := range c.units {
		if v == u {
			return !c.negate
		}
	}
	return c.negate
}

type rxInst struct {
	op    rxOp
	class *rxClass
	x, y  int
	sub   *jsRegexp
	neg   bool
}

// rxNode is the parsed pattern.
type rxNode struct {
	kind     string // "alt", "seq", "unit", "group", "look", "bol", "eol", "repeat"
	children []*rxNode
	class    *rxClass
	neg      bool
	min, max int // repeat; max -1 is unbounded
}

var errRegexp = errors.New("unsupported regular expression")

func compileJSRegexp(source []uint16) (*jsRegexp, error) {
	p := &rxParser{src: source}
	node, err := p.alternation()
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.src) {
		return nil, errRegexp
	}
	return compileRx(node)
}

func compileRx(node *rxNode) (*jsRegexp, error) {
	re := &jsRegexp{}
	if err := re.emit(node); err != nil {
		return nil, err
	}
	re.prog = append(re.prog, rxInst{op: rxMatch})
	return re, nil
}

type rxParser struct {
	src []uint16
	pos int
}

func (p *rxParser) more() bool { return p.pos < len(p.src) }
func (p *rxParser) at(c uint16) bool {
	return p.pos < len(p.src) && p.src[p.pos] == c
}

func (p *rxParser) alternation() (*rxNode, error) {
	alt := &rxNode{kind: "alt"}
	for {
		seq, err := p.sequence()
		if err != nil {
			return nil, err
		}
		alt.children = append(alt.children, seq)
		if !p.at('|') {
			return alt, nil
		}
		p.pos++
	}
}

func (p *rxParser) sequence() (*rxNode, error) {
	seq := &rxNode{kind: "seq"}
	for p.more() && !p.at('|') && !p.at(')') {
		atom, err := p.atom()
		if err != nil {
			return nil, err
		}
		min, max, ok := p.quantifier()
		if ok {
			if atom.kind == "bol" || atom.kind == "eol" || atom.kind == "look" {
				return nil, errRegexp
			}
			atom = &rxNode{kind: "repeat", children: []*rxNode{atom}, min: min, max: max}
			if p.at('?') {
				p.pos++ // lazy
			}
		}
		seq.children = append(seq.children, atom)
	}
	return seq, nil
}

func (p *rxParser) quantifier() (int, int, bool) {
	if !p.more() {
		return 0, 0, false
	}
	switch p.src[p.pos] {
	case '*':
		p.pos++
		return 0, -1, true
	case '+':
		p.pos++
		return 1, -1, true
	case '?':
		p.pos++
		return 0, 1, true
	case '{':
		// {n}, {n,} or {n,m}; anything else is a literal brace.
		i := p.pos + 1
		number := func() (int, bool) {
			start, n := i, 0
			for i < len(p.src) && p.src[i] >= '0' && p.src[i] <= '9' && n < 1000 {
				n = n*10 + int(p.src[i]-'0')
				i++
			}
			return n, i > start
		}
		min, ok := number()
		if !ok {
			return 0, 0, false
		}
		max := min
		if i < len(p.src) && p.src[i] == ',' {
			i++
			if m, ok := number(); ok {
				max = m
			} else {
				max = -1
			}
		}
		if i >= len(p.src) || p.src[i] != '}' || max != -1 && max < min {
			return 0, 0, false
		}
		p.pos = i + 1
		return min, max, true
	}
	return 0, 0, false
}

func (p *rxParser) atom() (*rxNode, error) {
	c := p.src[p.pos]
	p.pos++
	switch c {
	case '^':
		return &rxNode{kind: "bol"}, nil
	case '$':
		return &rxNode{kind: "eol"}, nil
	case '.':
		return &rxNode{kind: "unit", class: &rxClass{dot: true}}, nil
	case '*', '+', '?':
		return nil, errRegexp
	case '\\':
		u, err := p.escaped()
		if err != nil {
			return nil, err
		}
		return &rxNode{kind: "unit", class: &rxClass{units: []uint16{u}}}, nil
	case '[':
		class := &rxClass{}
		if p.at('^') {
			class.negate = true
			p.pos++
		}
		for {
			if !p.more() {
				return nil, errRegexp
			}
			u := p.src[p.pos]
			p.pos++
			if u == ']' {
				break
			}
			if u == '-' || u == '[' {
				return nil, errRegexp
			}
			if u == '\\' {
				var err error
				if u, err = p.escaped(); err != nil {
					return nil, err
				}
			}
			class.units = append(class.units, u)
		}
		if len(class.units) == 0 {
			return nil, errRegexp
		}
		return &rxNode{kind: "unit", class: class}, nil
	case '(':
		node := &rxNode{kind: "group"}
		if p.at('?') {
			if p.pos+1 >= len(p.src) {
				return nil, errRegexp
			}
			switch p.src[p.pos+1] {
			case ':':
			case '=':
				node = &rxNode{kind: "look"}
			case '!':
				node = &rxNode{kind: "look", neg: true}
			default:
				return nil, errRegexp
			}
			p.pos += 2
		}
		inner, err := p.alternation()
		if err != nil {
			return nil, err
		}
		if !p.at(')') {
			return nil, errRegexp
		}
		p.pos++
		node.children = []*rxNode{inner}
		return node, nil
	}
	return &rxNode{kind: "unit", class: &rxClass{units: []uint16{c}}}, nil
}

// escaped is an identity escape; escapes of word characters have other
// meanings in JavaScript and do not occur in picomatch's output here.
func (p *rxParser) escaped() (uint16, error) {
	if !p.more() {
		return 0, errRegexp
	}
	u := p.src[p.pos]
	p.pos++
	if isWord(u) {
		return 0, errRegexp
	}
	return u, nil
}

func (re *jsRegexp) emit(n *rxNode) error {
	switch n.kind {
	case "alt":
		// split L1, next; L1: a; jmp end; next: split L2, ... ; last: z
		var jumps []int
		for i, child := range n.children {
			if i < len(n.children)-1 {
				split := len(re.prog)
				re.prog = append(re.prog, rxInst{op: rxSplit, x: split + 1})
				if err := re.emit(child); err != nil {
					return err
				}
				jumps = append(jumps, len(re.prog))
				re.prog = append(re.prog, rxInst{op: rxJmp})
				re.prog[split].y = len(re.prog)
				continue
			}
			if err := re.emit(child); err != nil {
				return err
			}
		}
		for _, j := range jumps {
			re.prog[j].x = len(re.prog)
		}
	case "seq":
		for _, child := range n.children {
			if err := re.emit(child); err != nil {
				return err
			}
		}
	case "group":
		return re.emit(n.children[0])
	case "unit":
		re.prog = append(re.prog, rxInst{op: rxUnit, class: n.class})
	case "bol":
		re.prog = append(re.prog, rxInst{op: rxBol})
	case "eol":
		re.prog = append(re.prog, rxInst{op: rxEol})
	case "look":
		sub, err := compileRx(n.children[0])
		if err != nil {
			return err
		}
		re.prog = append(re.prog, rxInst{op: rxLook, sub: sub, neg: n.neg})
	case "repeat":
		if n.min > 64 || n.max > 64 {
			return errRegexp
		}
		for i := 0; i < n.min; i++ {
			if err := re.emit(n.children[0]); err != nil {
				return err
			}
		}
		if n.max == -1 {
			// L: split body, end; body; jmp L
			loop := len(re.prog)
			re.prog = append(re.prog, rxInst{op: rxSplit, x: loop + 1})
			if err := re.emit(n.children[0]); err != nil {
				return err
			}
			re.prog = append(re.prog, rxInst{op: rxJmp, x: loop})
			re.prog[loop].y = len(re.prog)
			return nil
		}
		for i := n.min; i < n.max; i++ {
			split := len(re.prog)
			re.prog = append(re.prog, rxInst{op: rxSplit, x: split + 1})
			if err := re.emit(n.children[0]); err != nil {
				return err
			}
			re.prog[split].y = len(re.prog)
		}
	default:
		return errRegexp
	}
	return nil
}

// match reports whether the expression matches the input at position 0
// (it is anchored by its own ^ and $).
func (re *jsRegexp) match(input []uint16) bool {
	return re.matchAt(input, 0, map[*jsRegexp]map[int]bool{}, false)
}

// matchAt reports whether the program reaches its end from position start;
// looks caches the lookahead answers per sub-program and position. A
// lookahead runs at many positions but visits few of them, so it keeps its
// visited pairs in a map (sparse) instead of a table over the whole input.
func (re *jsRegexp) matchAt(input []uint16, start int, looks map[*jsRegexp]map[int]bool, sparse bool) bool {
	width := len(input) + 1
	var table []bool
	var seen map[int]bool
	if sparse {
		seen = map[int]bool{}
	} else {
		table = make([]bool, len(re.prog)*width)
	}
	type thread struct{ pc, pos int }
	stack := []thread{{0, start}}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		pc, pos := t.pc, t.pos
		for {
			key := pc*width + pos
			if sparse {
				if seen[key] {
					break
				}
				seen[key] = true
			} else {
				if table[key] {
					break
				}
				table[key] = true
			}
			inst := &re.prog[pc]
			advance := false
			switch inst.op {
			case rxMatch:
				return true
			case rxUnit:
				if pos < len(input) && inst.class.accepts(input[pos]) {
					pc, pos, advance = pc+1, pos+1, true
				}
			case rxSplit:
				stack = append(stack, thread{inst.y, pos})
				pc, advance = inst.x, true
			case rxJmp:
				pc, advance = inst.x, true
			case rxBol:
				if pos == 0 {
					pc, advance = pc+1, true
				}
			case rxEol:
				if pos == len(input) {
					pc, advance = pc+1, true
				}
			case rxLook:
				cache := looks[inst.sub]
				if cache == nil {
					cache = map[int]bool{}
					looks[inst.sub] = cache
				}
				found, ok := cache[pos]
				if !ok {
					found = inst.sub.matchAt(input, pos, looks, true)
					cache[pos] = found
				}
				if found != inst.neg {
					pc, advance = pc+1, true
				}
			}
			if !advance {
				break
			}
		}
	}
	return false
}
