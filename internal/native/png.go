package native

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
)

// screenshotPNGInvalid is the one error assertScreenshotPNG throws.
const screenshotPNGInvalid = "Browser evidence is not a complete supported PNG screenshot"

var (
	chunkIHDR = [4]byte{'I', 'H', 'D', 'R'}
	chunkIDAT = [4]byte{'I', 'D', 'A', 'T'}
	chunkIEND = [4]byte{'I', 'E', 'N', 'D'}
)

// inflateAtMost reads r to its end, or until it has produced limit bytes,
// growing the buffer as output arrives rather than allocating limit bytes
// up front. Decoded pixels are bytes, never text.
func inflateAtMost(r io.Reader, limit uint64) ([]byte, error) {
	out := make([]byte, 0, min(limit, 64*1024))
	for uint64(len(out)) < limit {
		if len(out) == cap(out) {
			out = append(out, 0)[:len(out)]
		}
		room := min(uint64(cap(out)-len(out)), limit-uint64(len(out)))
		n, err := r.Read(out[len(out) : len(out)+int(room)])
		out = out[:len(out)+n]
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isASCIILetter(b byte) bool { return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' }
func isASCIIUpper(b byte) bool  { return b >= 'A' && b <= 'Z' }
func isASCIILower(b byte) bool  { return b >= 'a' && b <= 'z' }

// assertScreenshotPNG is assertScreenshotPNG in the Workkeel 2.x module
// workkeel-browser-check: a complete, non-interlaced, eight-bit RGB or RGBA PNG
// whose chunks, CRCs, zlib stream and scanline filter bytes are all valid, with
// the decoded size bounded before inflation. Every failure is the same error,
// so only whether the bytes pass matters; the checks run in Node's order all
// the same.
func assertScreenshotPNG(data []byte) error {
	invalid := plain(screenshotPNGInvalid)
	if len(data) < 8 || !bytes.Equal(data[:8], pngSignature) {
		return invalid
	}
	offset, size := 8, len(data)
	var width, height, channels uint64
	ended, idatEnded := false, false
	var compressed [][]byte
	for offset < size {
		if size-offset < 12 {
			return invalid
		}
		// end is at most offset + 12 + 2^32 - 1; int is 64 bits here.
		chunk := uint64(binary.BigEndian.Uint32(data[offset:]))
		end := uint64(offset) + 12 + chunk
		if end > uint64(size) {
			return invalid
		}
		var kind [4]byte
		copy(kind[:], data[offset+4:offset+8])
		body := data[offset+8 : end-4]
		// /^[A-Za-z]{2}[A-Z][A-Za-z]$/ on the latin1 type: bytes 128 and up
		// are not ASCII letters.
		if !isASCIILetter(kind[0]) || !isASCIILetter(kind[1]) || !isASCIIUpper(kind[2]) || !isASCIILetter(kind[3]) {
			return invalid
		}
		if crc32.ChecksumIEEE(data[offset+4:end-4]) != binary.BigEndian.Uint32(data[end-4:]) {
			return invalid
		}
		if offset == 8 && kind != chunkIHDR {
			return invalid
		}
		switch kind {
		case chunkIHDR:
			if offset != 8 || chunk != 13 {
				return invalid
			}
			width = uint64(binary.BigEndian.Uint32(body[0:]))
			height = uint64(binary.BigEndian.Uint32(body[4:]))
			if width == 0 || height == 0 || width > 10000 || height > 10000 || width*height > 16000000 ||
				body[8] != 8 || body[9] != 2 && body[9] != 6 || body[10] != 0 || body[11] != 0 || body[12] != 0 {
				return invalid
			}
			channels = 3
			if body[9] == 6 {
				channels = 4
			}
		case chunkIDAT:
			if idatEnded {
				return invalid
			}
			compressed = append(compressed, body)
		default:
			if len(compressed) > 0 {
				idatEnded = true
			}
			if kind == chunkIEND {
				if chunk != 0 || end != uint64(size) {
					return invalid
				}
				ended = true
			} else if !isASCIILower(kind[0]) {
				// /^[a-z][A-Za-z]{3}$/: the rest are letters already.
				return invalid
			}
		}
		offset = int(end)
	}
	if !ended || len(compressed) == 0 {
		return invalid
	}
	stream := bytes.Join(compressed, nil)
	stride := width*channels + 1
	expected := stride * height
	// inflateSync(bytes, {maxOutputLength: expected, info: true}): more
	// output than expected throws; then the output must be exactly expected
	// bytes and the zlib stream must use every input byte.
	// Node inflates without a preset dictionary, so zlib stops at a header
	// that asks for one (FDICT); compress/zlib would accept a dictionary ID
	// that matches the empty dictionary.
	if len(stream) >= 2 && stream[1]&0x20 != 0 {
		return invalid
	}
	input := bytes.NewReader(stream)
	reader, err := zlib.NewReader(input)
	if err != nil {
		return invalid
	}
	decoded, err := inflateAtMost(reader, expected+1)
	if err != nil || uint64(len(decoded)) != expected || input.Len() != 0 {
		return invalid
	}
	for row := uint64(0); row < height; row++ {
		if decoded[row*stride] > 4 {
			return invalid
		}
	}
	return nil
}
