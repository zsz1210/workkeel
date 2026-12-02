package native

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/adler32"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"testing"
)

// pngChunk is one chunk with its length and CRC.
func pngChunk(kind string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	out = append(out, kind...)
	out = append(out, body...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(append([]byte(kind), body...)))
}

func ihdr(width, height uint32, depth, colorType, compression, filter, interlace byte) []byte {
	body := binary.BigEndian.AppendUint32(nil, width)
	body = binary.BigEndian.AppendUint32(body, height)
	return pngChunk("IHDR", append(body, depth, colorType, compression, filter, interlace))
}

// scanlines is height rows of filter byte filter and width*channels pixel bytes.
func scanlines(width, height, channels int, filter byte) []byte {
	var raw []byte
	for y := 0; y < height; y++ {
		raw = append(raw, filter)
		for x := 0; x < width*channels; x++ {
			raw = append(raw, byte(x*7+y))
		}
	}
	return raw
}

func zlibBytes(raw []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	_, _ = w.Write(raw)
	_ = w.Close()
	return b.Bytes()
}

// zlibWith is a zlib stream with the header bytes cmf and flg around a raw
// deflate stream of raw (or the given deflate bytes).
func zlibWith(cmf, flg byte, deflate, raw []byte) []byte {
	out := append([]byte{cmf, flg}, deflate...)
	return binary.BigEndian.AppendUint32(out, adler32.Checksum(raw))
}

func rawDeflate(raw []byte) []byte {
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.BestCompression)
	_, _ = w.Write(raw)
	_ = w.Close()
	return b.Bytes()
}

func pngFile(chunks ...[]byte) []byte {
	return bytes.Join(append([][]byte{pngSignature}, chunks...), nil)
}

func encodedPNG(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pngCorpus is the named corpus: valid RGB and RGBA images, each structural
// failure assertScreenshotPNG checks, and zlib streams Node's zlib and Go's
// compress/zlib must judge alike.
func pngCorpus(t *testing.T) map[string][]byte {
	rgb := scanlines(3, 2, 3, 0)
	rgba := scanlines(2, 2, 4, 1)
	idat := zlibBytes(rgb)
	iend := pngChunk("IEND", nil)
	head := ihdr(3, 2, 8, 2, 0, 0, 0)
	opaque := image.NewRGBA(image.Rect(0, 0, 5, 4))
	alpha := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for i := range opaque.Pix {
		opaque.Pix[i] = 255
	}
	for i := range alpha.Pix {
		alpha.Pix[i] = byte(i * 13)
	}
	alpha.Set(0, 0, color.NRGBA{1, 2, 3, 4})
	gray := image.NewGray(image.Rect(0, 0, 2, 2))
	wide := image.NewRGBA(image.Rect(0, 0, 300, 3))
	for i := range wide.Pix {
		wide.Pix[i] = 255
	}
	badCRC := pngFile(head, pngChunk("IDAT", idat), iend)
	badCRC[len(badCRC)-1] ^= 1
	badIHDRCRC := pngFile(head, pngChunk("IDAT", idat), iend)
	badIHDRCRC[8+12+13-1] ^= 0x80
	long := zlibBytes(append(rgb, 0))
	short := zlibBytes(rgb[:len(rgb)-1])
	tooFar := zlibWith(0x78, 0xda, []byte{0x63, 0x00, 0x82, 0x01, 0x00}, rgb)
	stored := zlibWith(0x78, 0x01, append([]byte{0x01, byte(len(rgb)), 0, ^byte(len(rgb)), 0xff}, rgb...), rgb)
	smallWindow := zlibWith(0x08, 0x1d, rawDeflate(rgb), rgb)
	bigWindow := zlibWith(0x88, 0x98, rawDeflate(rgb), rgb)
	presetDict := zlibWith(0x78, 0xbb, append([]byte{0, 0, 0, 1}, rawDeflate(rgb)...), rgb)
	badAdler := append([]byte{}, idat...)
	badAdler[len(badAdler)-1] ^= 1
	corpus := map[string][]byte{
		"valid-rgb":              pngFile(head, pngChunk("IDAT", idat), iend),
		"valid-rgba":             pngFile(ihdr(2, 2, 8, 6, 0, 0, 0), pngChunk("IDAT", zlibBytes(rgba)), iend),
		"valid-encoded-rgb":      encodedPNG(t, opaque),
		"valid-encoded-rgba":     encodedPNG(t, alpha),
		"valid-wide":             encodedPNG(t, wide),
		"encoded-gray":           encodedPNG(t, gray),
		"valid-split-idat":       pngFile(head, pngChunk("IDAT", idat[:5]), pngChunk("IDAT", idat[5:]), iend),
		"valid-empty-idat-part":  pngFile(head, pngChunk("IDAT", nil), pngChunk("IDAT", idat), iend),
		"valid-ancillary":        pngFile(head, pngChunk("tEXt", []byte("a\x00b")), pngChunk("IDAT", idat), pngChunk("zzZz", nil), iend),
		"valid-stored":           pngFile(head, pngChunk("IDAT", stored), iend),
		"valid-filters":          pngFile(head, pngChunk("IDAT", zlibBytes(scanlines(3, 2, 3, 4))), iend),
		"empty":                  {},
		"signature-only":         append([]byte{}, pngSignature...),
		"short-signature":        pngSignature[:7],
		"bad-signature":          append([]byte{137, 80, 78, 71, 13, 10, 26, 11}, head...),
		"truncated-chunk":        pngFile(head, pngChunk("IDAT", idat), iend)[:40],
		"truncated-header":       pngFile(head, pngChunk("IDAT", idat), iend[:11]),
		"bad-crc":                badCRC,
		"bad-ihdr-crc":           badIHDRCRC,
		"missing-ihdr":           pngFile(pngChunk("IDAT", idat), iend),
		"missing-iend":           pngFile(head, pngChunk("IDAT", idat)),
		"missing-idat":           pngFile(head, iend),
		"zero-width":             pngFile(ihdr(0, 2, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"zero-height":            pngFile(ihdr(3, 0, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"huge-width":             pngFile(ihdr(10001, 1, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"huge-height":            pngFile(ihdr(1, 10001, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"huge-area":              pngFile(ihdr(10000, 1601, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"max-dimensions":         pngFile(ihdr(4294967295, 4294967295, 8, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"depth-16":               pngFile(ihdr(3, 2, 16, 2, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"palette":                pngFile(ihdr(3, 2, 8, 3, 0, 0, 0), pngChunk("IDAT", idat), iend),
		"compression-1":          pngFile(ihdr(3, 2, 8, 2, 1, 0, 0), pngChunk("IDAT", idat), iend),
		"filter-method-1":        pngFile(ihdr(3, 2, 8, 2, 0, 1, 0), pngChunk("IDAT", idat), iend),
		"interlaced":             pngFile(ihdr(3, 2, 8, 2, 0, 0, 1), pngChunk("IDAT", idat), iend),
		"ihdr-size-14":           pngFile(pngChunk("IHDR", append(append([]byte{}, head[8:21]...), 0)), pngChunk("IDAT", idat), iend),
		"second-ihdr":            pngFile(head, head, pngChunk("IDAT", idat), iend),
		"split-idat":             pngFile(head, pngChunk("IDAT", idat[:5]), pngChunk("tEXt", nil), pngChunk("IDAT", idat[5:]), iend),
		"unknown-critical":       pngFile(head, pngChunk("ABCD", nil), pngChunk("IDAT", idat), iend),
		"lowercase-third":        pngFile(head, pngChunk("abcd", nil), pngChunk("IDAT", idat), iend),
		"non-letter-type":        pngFile(head, pngChunk("ab1d", nil), pngChunk("IDAT", idat), iend),
		"latin1-type":            pngFile(head, pngChunk("a\xe9Cd", nil), pngChunk("IDAT", idat), iend),
		"iend-with-data":         pngFile(head, pngChunk("IDAT", idat), pngChunk("IEND", []byte{0})),
		"data-after-iend":        append(pngFile(head, pngChunk("IDAT", idat), iend), 0),
		"chunk-after-iend":       pngFile(head, pngChunk("IDAT", idat), iend, pngChunk("tEXt", nil)),
		"bad-zlib":               pngFile(head, pngChunk("IDAT", []byte{1, 2, 3, 4, 5}), iend),
		"empty-zlib":             pngFile(head, pngChunk("IDAT", nil), iend),
		"bad-adler":              pngFile(head, pngChunk("IDAT", badAdler), iend),
		"truncated-zlib":         pngFile(head, pngChunk("IDAT", idat[:len(idat)-1]), iend),
		"zlib-trailing-data":     pngFile(head, pngChunk("IDAT", append(append([]byte{}, idat...), 0)), iend),
		"zlib-second-stream":     pngFile(head, pngChunk("IDAT", append(append([]byte{}, idat...), idat...)), iend),
		"decoded-too-long":       pngFile(head, pngChunk("IDAT", long), iend),
		"decoded-too-short":      pngFile(head, pngChunk("IDAT", short), iend),
		"bad-filter-byte":        pngFile(head, pngChunk("IDAT", zlibBytes(scanlines(3, 2, 3, 5))), iend),
		"distance-too-far":       pngFile(head, pngChunk("IDAT", tooFar), iend),
		"small-window-header":    pngFile(head, pngChunk("IDAT", smallWindow), iend),
		"window-too-big":         pngFile(head, pngChunk("IDAT", bigWindow), iend),
		"preset-dictionary":      pngFile(head, pngChunk("IDAT", presetDict), iend),
		"huge-chunk-length":      append(pngFile(head), 0xff, 0xff, 0xff, 0xff, 'I', 'D', 'A', 'T', 0, 0, 0, 0),
		"ihdr-only-twelve-bytes": pngFile(pngChunk("IHDR", nil)),
	}
	return corpus
}

// mutations derives n inputs from the valid corpus entries with random
// byte flips, truncations, insertions and chunk-preserving body edits (with
// a recomputed CRC), from a fixed seed.
func mutations(corpus map[string][]byte, n int) map[string][]byte {
	r := rand.New(rand.NewSource(9301))
	var seeds [][]byte
	for _, name := range []string{"valid-rgb", "valid-rgba", "valid-encoded-rgb", "valid-encoded-rgba", "valid-wide", "valid-stored", "valid-split-idat"} {
		seeds = append(seeds, corpus[name])
	}
	out := map[string][]byte{}
	for i := 0; i < n; i++ {
		data := append([]byte{}, seeds[r.Intn(len(seeds))]...)
		switch r.Intn(5) {
		case 4:
			// Any zlib header with a valid FCHECK, CRC fixed.
			if at := bytes.Index(data, []byte("IDAT")); at >= 4 && binary.BigEndian.Uint32(data[at-4:]) >= 2 {
				size := int(binary.BigEndian.Uint32(data[at-4:]))
				cmf, flg := byte(r.Intn(256)), byte(r.Intn(256))&0xe0
				flg |= byte(31 - (int(cmf)<<8|int(flg))%31)
				if flg&0x1f == 31 {
					flg &^= 0x1f
				}
				data[at+4], data[at+5] = cmf, flg
				binary.BigEndian.PutUint32(data[at+4+size:], crc32.ChecksumIEEE(data[at:at+4+size]))
			}
		case 0:
			data[r.Intn(len(data))] ^= byte(1 << r.Intn(8))
		case 1:
			data = data[:r.Intn(len(data))]
		case 2:
			at := r.Intn(len(data) + 1)
			data = append(data[:at], append([]byte{byte(r.Intn(256))}, data[at:]...)...)
		default:
			// Flip a byte inside the IDAT data and fix the CRC, so the
			// zlib stream itself is what the checks see.
			if at := bytes.Index(data, []byte("IDAT")); at >= 4 {
				size := int(binary.BigEndian.Uint32(data[at-4:]))
				if size > 0 {
					data[at+4+r.Intn(size)] ^= byte(1 << r.Intn(8))
					binary.BigEndian.PutUint32(data[at+4+size:], crc32.ChecksumIEEE(data[at:at+4+size]))
				}
			}
		}
		out["mutation-"+string(rune('a'+i%26))+"-"+itoa(i)] = data
	}
	return out
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// TestScreenshotPNGMatchesNode runs the corpus through assertScreenshotPNG of
// the Workkeel 2.x module workkeel-browser-check and the Go port: both must
// accept or reject each input alike, with the same message.
func TestScreenshotPNGMatchesNode(t *testing.T) {
	corpus := pngCorpus(t)
	for name, data := range mutations(corpus, 5000) {
		corpus[name] = data
	}
	input := map[string]string{}
	for name, data := range corpus {
		input[name] = base64.StdEncoding.EncodeToString(data)
	}
	out := node(t, `const { assertScreenshotPNG } = await import(src + "/workkeel-browser-check.mjs");
const result = {};
for (const [name, data] of Object.entries(input)) {
  try { assertScreenshotPNG(Buffer.from(data, "base64")); result[name] = "ok"; } catch (error) { result[name] = error.message; }
}
process.stdout.write(JSON.stringify(result));`, input)
	var want map[string]string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for name, data := range corpus {
		got := "ok"
		if err := assertScreenshotPNG(data); err != nil {
			got = err.Error()
		}
		if got != want[name] {
			t.Errorf("%s: Go %q, Node %q", name, got, want[name])
		}
		if got == "ok" {
			accepted++
		}
	}
	// The corpus must exercise both answers.
	for _, name := range []string{"valid-rgb", "valid-rgba", "valid-encoded-rgb", "valid-encoded-rgba", "valid-wide", "valid-split-idat",
		"valid-empty-idat-part", "valid-ancillary", "valid-stored", "valid-filters", "small-window-header"} {
		if want[name] != "ok" {
			t.Errorf("%s: Node rejects a corpus entry meant to be valid: %q", name, want[name])
		}
	}
	if accepted == 0 || accepted == len(corpus) {
		t.Fatalf("corpus accepted %d of %d", accepted, len(corpus))
	}
	t.Logf("%d inputs, %d accepted by both", len(corpus), accepted)
}
