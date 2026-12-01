package main

import (
	"encoding/binary"
	hexenc "encoding/hex"
	"fmt"
	"hash/crc32"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-requirement-outcomes.txtar.

// requirementOutcomesZlib holds zlib.deflateSync (Node's zlib, default
// level) of the PNG corpus's image rows, and zlib.deflateRawSync of the
// plain rows. Go's compress/zlib writes different (equally valid) bytes; the
// fixture files must stay byte-identical, so the bytes are kept here.
var requirementOutcomesZlib = map[string]string{
	"rows":        "789c636060e7139551d632b46060e4e0179355d136b2040010a90202",   // rows(3, 2, 3)
	"rows-rgba":   "789c636460e7139551d6326464e4e0179355d13602000bcd0193",       // rows(2, 2, 4, 1)
	"rows-filter": "789c636560e7139551d632b46065e4e0179355d136b20400113f020c",   // rows(3, 2, 3, 5)
	"rows-long":   "789c636060e7139551d632b46060e4e0179355d136b264000012ab0202", // rows(3, 2, 3) + [0]
	"raw":         "636060e7139551d632b46060e4e0179355d136b20400",               // deflateRawSync(rows(3, 2, 3))
}

// requirementOutcomesWrite is outcome.mjs: it writes a
// workkeel.requirement-outcomes/v1 report (see the outcome helper).
func requirementOutcomesWrite(task, phase, out, agent, modsText string) error {
	decisionData, err := os.ReadFile("decision.md")
	if err != nil {
		return err
	}
	decision := sha256Hex(decisionData)
	// modsText.replace(/@([A-Z]+)@/g, ...): DECISION is the digest, other
	// names are environment variables ("undefined" when unset).
	var b strings.Builder
	for i := 0; i < len(modsText); {
		if modsText[i] == '@' {
			j := i + 1
			for j < len(modsText) && modsText[j] >= 'A' && modsText[j] <= 'Z' {
				j++
			}
			if j > i+1 && j < len(modsText) && modsText[j] == '@' {
				name := modsText[i+1 : j]
				if name == "DECISION" {
					b.WriteString(decision)
				} else if v, ok := os.LookupEnv(name); ok {
					b.WriteString(v)
				} else {
					b.WriteString("undefined")
				}
				i = j + 1
				continue
			}
		}
		b.WriteByte(modsText[i])
		i++
	}
	mods, err := parseJSON(b.String())
	if err != nil {
		return err
	}
	record, err := readObject(".ai-org/work-items/" + task + ".json")
	if err != nil {
		return err
	}
	var requirements string
	if jsv.Truthy(jsv.Get(mods, "stale")) {
		text, err := readText("requirements.json")
		if err != nil {
			return err
		}
		requirements = sha256Hex([]byte(strings.Replace(text, "guide-doc", "guide-old", 1)))
	} else {
		sum, err := fileSHA256("requirements.json")
		if err != nil {
			return err
		}
		requirements = sum
	}
	pin := func(p jsv.Value) (jsv.Value, error) {
		a, ok := jsv.Arr(p)
		if !ok {
			return p, nil
		}
		at := func(i int) jsv.Value {
			if i < len(a) {
				return a[i]
			}
			return jsv.Undefined
		}
		path, ok := jsv.Str(at(0))
		if !ok {
			return nil, fmt.Errorf("pin path %v is not a string", at(0))
		}
		sum, err := fileSHA256(path)
		if err != nil {
			return nil, err
		}
		var digest jsv.Value = sum
		if s, ok := jsv.Str(at(2)); ok && s == "array" {
			digest = jsv.A(sum)
		}
		return jsv.O("path", path, "sha256", digest, "kind", at(1)), nil
	}
	pins := jsv.Get(mods, "pins")
	if jsv.IsNullish(pins) {
		pins = jsv.A(jsv.A("docs/guide.md", "observation"))
	}
	pinList, ok := jsv.Arr(pins)
	if !ok {
		return errNotArray("pins")
	}
	evidence := make([]jsv.Value, len(pinList))
	for i, p := range pinList {
		if evidence[i], err = pin(p); err != nil {
			return err
		}
	}
	row := mergeObject(jsv.O("id", "R1", "status", "pass", "observation", "Observed in the candidate.",
		"sources", jsv.A(jsv.O("path", "decision.md", "sha256", decision)), "evidence", evidence), jsv.Obj(jsv.Get(mods, "row")))
	head, err := gitOutput("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	report := mergeObject(jsv.O("schema_version", "workkeel.requirement-outcomes/v1", "task_id", task,
		"contract_sha256", record.Get("contract_sha256"), "candidate_revision", head,
		"requirements_sha256", sha256Hex([]byte(formatJSON(jsv.O(
			"documents", jsv.A(jsv.O("path", "requirements.json", "sha256", requirements)),
			"sources", jsv.A(jsv.O("path", "decision.md", "sha256", decision)))))),
		"phase", phase, "actor", jsv.O("agent_id", agent, "principal_id", "owner"), "requirements", jsv.A(row),
		"open_findings", jsv.A()), jsv.Obj(jsv.Get(mods, "top")))
	if del := jsv.Get(mods, "delete"); !jsv.IsNullish(del) {
		keys, ok := jsv.Arr(del)
		if !ok {
			return errNotArray("delete")
		}
		for _, k := range keys {
			report.Delete(jsString(k))
		}
	}
	guideData, err := os.ReadFile("docs/guide.md")
	if err != nil {
		return err
	}
	guide := jsv.QuoteString(sha256Hex(guideData))
	if deep := jsv.Get(mods, "deep"); jsv.Truthy(deep) {
		report.Set(jsString(deep), "#DEEP#")
	}
	nested := func(inner string, n int) string {
		return strings.Repeat("[", n) + inner + strings.Repeat("]", n)
	}
	text := formatJSON(report)
	text = strings.ReplaceAll(text, `"#DEEP#"`, nested("", 300))
	text = strings.ReplaceAll(text, `"#DEEPSHA#"`, nested(guide, 300))
	var convErr error
	replaceN := func(re *regexp.Regexp, inner string) {
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			n, err := strconv.Atoi(re.FindStringSubmatch(m)[1])
			if err != nil {
				convErr = err
			}
			return nested(inner, n)
		})
	}
	replaceN(requirementOutcomesDeepN, "")
	replaceN(requirementOutcomesDeepShaN, guide)
	if convErr != nil {
		return convErr
	}
	return writeText(out, text)
}

var (
	requirementOutcomesDeepN    = regexp.MustCompile(`"#DEEP:(\d+)#"`)
	requirementOutcomesDeepShaN = regexp.MustCompile(`"#DEEPSHA:(\d+)#"`)
)

func init() {
	// make-requirements: writes requirements.json: R1 (docs), V1 (ui,
	// visual) and R0 (superseded by R1), each quoting decision.md.
	register("requirement-outcomes:make-requirements", "make-requirements.mjs", func(h *hctx) error {
		sum, err := fileSHA256("decision.md")
		if err != nil {
			return err
		}
		source := func(quote string) []jsv.Value {
			return jsv.A(jsv.O("path", "decision.md", "sha256", sum, "quote", quote))
		}
		doc := jsv.O("schema_version", "workkeel.requirements/v1", "id", "guide-doc", "requirements", jsv.A(
			jsv.O("id", "R1", "criterion", "The guide exists", "paths", jsv.A("docs"), "sources", source("The guide must exist"),
				"superseded_by", nil, "visual", false),
			jsv.O("id", "V1", "criterion", "The screen shows the guide", "paths", jsv.A("ui"),
				"sources", source("The screen must show the guide"), "superseded_by", nil, "visual", true),
			jsv.O("id", "R0", "criterion", "An old guide rule", "paths", jsv.A("docs"), "sources", source("guide"),
				"superseded_by", "R1", "visual", false)))
		return writeText("requirements.json", formatJSON(doc))
	})
	// outcome TASK PHASE OUT AGENT [MODS]: writes a requirement outcome
	// report for TASK, PHASE, by AGENT, for the candidate at HEAD, with one
	// passing row for R1, to OUT. MODS is JSON: "top" sets report fields,
	// "delete" removes them, "row" sets row fields, "pins" replaces the
	// row's evidence ([path, kind] pins get the file's digest, [path, kind,
	// "array"] the digest in an array; other values are kept), "stale" pins
	// an older requirements.json, "deep" sets that field to 300 nested
	// arrays. "#DEEP#" / "#DEEPSHA#" string values become 300 nested arrays
	// (around the digest of docs/guide.md); "#DEEP:N#" and "#DEEPSHA:N#" nest
	// N levels. @NAME@ is $NAME, and @DECISION@ the digest of decision.md.
	register("requirement-outcomes:outcome", "outcome.mjs", func(h *hctx) error {
		mods := "{}"
		if h.hasArg(4) {
			mods = h.arg(4)
		}
		return requirementOutcomesWrite(h.arg(0), h.arg(1), h.arg(2), h.arg(3), mods)
	})
	// shot NAME: writes .ai-org/reports/u.json for t-ui: V1 passing with the
	// screenshot pin shots/NAME.png.
	register("requirement-outcomes:shot", "shot.mjs", func(h *hctx) error {
		mods := compactJSON(jsv.O("row", jsv.O("id", "V1"), "pins", jsv.A(jsv.A("ui/index.html", "observation"),
			jsv.A("shots/"+h.arg(0)+".png", "screenshot"))))
		return requirementOutcomesWrite("t-ui", "delivery", ".ai-org/reports/u.json", "builder", mods)
	})
	// png DIR: writes the PNG corpus into DIR.
	register("requirement-outcomes:png", "png.mjs", func(h *hctx) error {
		dir := h.arg(0)
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
		z := func(name string) []byte {
			data, err := hexenc.DecodeString(requirementOutcomesZlib[name])
			if err != nil {
				panic(err)
			}
			return data
		}
		cat := func(parts ...[]byte) []byte {
			var out []byte
			for _, p := range parts {
				out = append(out, p...)
			}
			return out
		}
		u32 := func(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }
		chunk := func(typ string, body []byte) []byte {
			return cat(u32(uint32(len(body))), []byte(typ), body, u32(crc32.ChecksumIEEE(cat([]byte(typ), body))))
		}
		ihdr := func(w, ht uint32, depth, color, interlace byte) []byte {
			return chunk("IHDR", cat(u32(w), u32(ht), []byte{depth, color, 0, 0, interlace}))
		}
		sig := []byte{137, 80, 78, 71, 13, 10, 26, 10}
		png := func(chunks ...[]byte) []byte { return cat(append([][]byte{sig}, chunks...)...) }
		idat, iend, head := z("rows"), chunk("IEND", nil), ihdr(3, 2, 8, 2, 0)
		valid := png(head, chunk("IDAT", idat), iend)
		badCrc := cat(valid)
		badCrc[len(badCrc)-1] ^= 1
		// FDICT set, dictionary ID 1 (the Adler-32 of no bytes); the trailer
		// is never reached.
		dict := cat([]byte{0x78, 0xbb, 0, 0, 0, 1}, z("raw"), u32(0))
		corpus := []struct {
			name string
			data []byte
		}{
			{"valid-rgba", png(ihdr(2, 2, 8, 6, 0), chunk("tEXt", []byte("a\x00b")), chunk("IDAT", z("rows-rgba")), iend)},
			{"bad-signature", cat([]byte{137, 80, 78, 71, 13, 10, 26, 11}, valid[8:])},
			{"truncated-chunk", valid[:40]},
			{"bad-crc", badCrc},
			{"missing-ihdr", png(chunk("IDAT", idat), iend)},
			{"missing-iend", png(head, chunk("IDAT", idat))},
			{"zero-width", png(ihdr(0, 2, 8, 2, 0), chunk("IDAT", idat), iend)},
			{"zero-height", png(ihdr(3, 0, 8, 2, 0), chunk("IDAT", idat), iend)},
			{"huge-width", png(ihdr(10001, 1, 8, 2, 0), chunk("IDAT", idat), iend)},
			{"huge-area", png(ihdr(10000, 1601, 8, 2, 0), chunk("IDAT", idat), iend)},
			{"bad-zlib", png(head, chunk("IDAT", []byte{1, 2, 3, 4, 5}), iend)},
			{"zlib-trailing-data", png(head, chunk("IDAT", cat(idat, []byte{0})), iend)},
			{"decoded-too-long", png(head, chunk("IDAT", z("rows-long")), iend)},
			{"data-after-iend", cat(valid, []byte{0})},
			{"interlaced", png(ihdr(3, 2, 8, 2, 1), chunk("IDAT", idat), iend)},
			{"bad-filter", png(head, chunk("IDAT", z("rows-filter")), iend)},
			{"split-idat", png(head, chunk("IDAT", idat[:5]), chunk("tEXt", nil), chunk("IDAT", idat[5:]), iend)},
			{"preset-dictionary", png(head, chunk("IDAT", dict), iend)},
		}
		for _, c := range corpus {
			if err := writeText(dir+"/"+c.name+".png", string(c.data)); err != nil {
				return err
			}
		}
		return nil
	})
	// deep FILE N [TEXT]: writes N nested arrays to FILE; with TEXT, TEXT
	// with its first @@ replaced by the nested arrays.
	register("requirement-outcomes:deep", "deep.mjs", func(h *hctx) error {
		n, err := strconv.Atoi(h.arg(1))
		if err != nil {
			return err
		}
		deep := strings.Repeat("[", n) + strings.Repeat("]", n)
		text := "@@"
		if h.hasArg(2) {
			text = h.arg(2)
		}
		return writeText(h.arg(0), strings.Replace(text, "@@", deep, 1))
	})
	// link TARGET PATH: creates the symlink PATH pointing at TARGET.
	register("requirement-outcomes:link", "link.mjs", func(h *hctx) error {
		return os.Symlink(h.arg(0), h.arg(1))
	})
	// handoff-request ID OUT EVIDENCE: writes the request form of a handoff
	// of task ID to OUT with the JSON EVIDENCE as its evidence.
	register("requirement-outcomes:handoff-request", "handoff-request.mjs", func(h *hctx) error {
		record, err := readObject(".ai-org/work-items/" + h.arg(0) + ".json")
		if err != nil {
			return err
		}
		claim := objectAt(record, "claim")
		if claim == nil {
			return errNotObject("claim")
		}
		head, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		evidence, err := parseJSON(h.arg(2))
		if err != nil {
			return err
		}
		return writeText(h.arg(1), compactJSON(jsv.O("operation_id", "handoff-req", "expected_version", record.Get("version"),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "claim_id", claim.Get("id"), "revision", head,
			"summary", "Guide", "evidence", evidence, "unresolved", jsv.A()))+"\n")
	})
}
