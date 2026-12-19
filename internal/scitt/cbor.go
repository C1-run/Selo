// Package scitt implements the narrow Selo profile of RFC 9943 SCITT Signed
// Statements. It uses a small, definite-length CBOR codec so the toolchain has
// no third-party CBOR dependency.
package scitt

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

func writeHead(w *bytes.Buffer, major byte, n uint64) {
	switch {
	case n < 24:
		w.WriteByte(major<<5 | byte(n))
	case n <= math.MaxUint8:
		w.WriteByte(major<<5 | 24)
		w.WriteByte(byte(n))
	case n <= math.MaxUint16:
		w.WriteByte(major<<5 | 25)
		_ = binary.Write(w, binary.BigEndian, uint16(n))
	case n <= math.MaxUint32:
		w.WriteByte(major<<5 | 26)
		_ = binary.Write(w, binary.BigEndian, uint32(n))
	default:
		w.WriteByte(major<<5 | 27)
		_ = binary.Write(w, binary.BigEndian, n)
	}
}

func writeUint(w *bytes.Buffer, n uint64) { writeHead(w, 0, n) }

func writeInt(w *bytes.Buffer, n int64) {
	if n >= 0 {
		writeHead(w, 0, uint64(n))
		return
	}
	writeHead(w, 1, uint64(-1-n))
}

func writeBytes(w *bytes.Buffer, b []byte) {
	writeHead(w, 2, uint64(len(b)))
	w.Write(b)
}

func writeText(w *bytes.Buffer, s string) {
	writeHead(w, 3, uint64(len(s)))
	w.WriteString(s)
}

func writeArray(w *bytes.Buffer, n int) { writeHead(w, 4, uint64(n)) }
func writeMap(w *bytes.Buffer, n int)   { writeHead(w, 5, uint64(n)) }

type cborItem struct {
	major byte
	uint  uint64
	bytes []byte
	text  string
	items []cborItem
	pairs map[string]cborItem
}

func readHead(data []byte, off int) (major byte, n uint64, next int, err error) {
	if off >= len(data) {
		return 0, 0, 0, fmt.Errorf("cbor: unexpected end of input")
	}
	first := data[off]
	major = first >> 5
	ai := first & 0x1f
	off++
	if ai < 24 {
		return major, uint64(ai), off, nil
	}
	switch ai {
	case 24:
		if off+1 > len(data) {
			return 0, 0, 0, fmt.Errorf("cbor: truncated 1-byte argument")
		}
		return major, uint64(data[off]), off + 1, nil
	case 25:
		if off+2 > len(data) {
			return 0, 0, 0, fmt.Errorf("cbor: truncated 2-byte argument")
		}
		return major, uint64(binary.BigEndian.Uint16(data[off:])), off + 2, nil
	case 26:
		if off+4 > len(data) {
			return 0, 0, 0, fmt.Errorf("cbor: truncated 4-byte argument")
		}
		return major, uint64(binary.BigEndian.Uint32(data[off:])), off + 4, nil
	case 27:
		if off+8 > len(data) {
			return 0, 0, 0, fmt.Errorf("cbor: truncated 8-byte argument")
		}
		return major, binary.BigEndian.Uint64(data[off:]), off + 8, nil
	default:
		return 0, 0, 0, fmt.Errorf("cbor: indefinite-length or invalid additional info %d at offset %d (byte %02x)", ai, off-1, first)
	}
}

func readItem(data []byte, off int) (cborItem, int, error) {
	major, n, next, err := readHead(data, off)
	if err != nil {
		return cborItem{}, 0, err
	}
	item := cborItem{major: major, uint: n}
	switch major {
	case 0, 1:
		return item, next, nil
	case 2:
		if next+int(n) > len(data) {
			return cborItem{}, 0, fmt.Errorf("cbor: byte string exceeds input")
		}
		item.bytes = append([]byte(nil), data[next:next+int(n)]...)
		return item, next + int(n), nil
	case 3:
		if next+int(n) > len(data) {
			return cborItem{}, 0, fmt.Errorf("cbor: text string exceeds input")
		}
		item.text = string(data[next : next+int(n)])
		return item, next + int(n), nil
	case 4:
		for i := uint64(0); i < n; i++ {
			child, pos, err := readItem(data, next)
			if err != nil {
				return cborItem{}, 0, err
			}
			item.items = append(item.items, child)
			next = pos
		}
		return item, next, nil
	case 5:
		item.pairs = map[string]cborItem{}
		for i := uint64(0); i < n; i++ {
			key, pos, err := readItem(data, next)
			if err != nil {
				return cborItem{}, 0, err
			}
			val, pos2, err := readItem(data, pos)
			if err != nil {
				return cborItem{}, 0, err
			}
			if key.major != 3 && key.major != 0 && key.major != 1 {
				return cborItem{}, 0, fmt.Errorf("cbor: unsupported map key type %d", key.major)
			}
			k := key.text
			if k == "" {
				if key.major == 0 {
					k = fmt.Sprintf("i:%d", key.uint)
				} else {
					k = fmt.Sprintf("i:%d", -1-int64(key.uint))
				}
			}
			item.pairs[k] = val
			next = pos2
		}
		return item, next, nil
	default:
		return cborItem{}, 0, fmt.Errorf("cbor: unsupported major type %d", major)
	}
}

func decodeItem(data []byte) (cborItem, error) {
	item, next, err := readItem(data, 0)
	if err != nil {
		return cborItem{}, err
	}
	if next != len(data) {
		return cborItem{}, fmt.Errorf("cbor: %d trailing bytes", len(data)-next)
	}
	return item, nil
}
