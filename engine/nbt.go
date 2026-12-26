package engine

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
)

// A small reader for NBT, the format of Minecraft's level.dat. Java Edition uses
// gzip + big-endian; Bedrock Edition uses little-endian after an 8-byte header.

type nbtReader struct {
	b     []byte
	p     int
	o     binary.ByteOrder
	names []span // position of every LevelName string (length prefix included)
	depth int
}

type span struct{ start, end int }

var errNBT = errors.New("level.dat is damaged or in an unknown format")

func (r *nbtReader) take(n int) []byte {
	if n < 0 || n > len(r.b)-r.p {
		panic(errNBT)
	}
	s := r.b[r.p : r.p+n]
	r.p += n
	return s
}
func (r *nbtReader) u8() byte   { return r.take(1)[0] }
func (r *nbtReader) i16() int16 { return int16(r.o.Uint16(r.take(2))) }
func (r *nbtReader) i32() int32 { return int32(r.o.Uint32(r.take(4))) }
func (r *nbtReader) i64() int64 { return int64(r.o.Uint64(r.take(8))) }
func (r *nbtReader) str() string {
	n := int(r.o.Uint16(r.take(2)))
	return string(r.take(n))
}

func (r *nbtReader) value(t byte, name string) any {
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > 512 {
		panic(errNBT)
	}
	switch t {
	case 1:
		return int64(int8(r.u8()))
	case 2:
		return int64(r.i16())
	case 3:
		return int64(r.i32())
	case 4:
		return r.i64()
	case 5:
		return float64(math.Float32frombits(uint32(r.i32())))
	case 6:
		return math.Float64frombits(uint64(r.i64()))
	case 7:
		r.take(int(r.i32()))
		return nil
	case 8:
		s := r.p
		v := r.str()
		if name == "LevelName" {
			r.names = append(r.names, span{s, r.p})
		}
		return v
	case 9:
		et, n := r.u8(), int(r.i32())
		if n > 0 && et == 0 {
			panic(errNBT)
		}
		var l []any
		for i := 0; i < n; i++ {
			v := r.value(et, "")
			if len(l) < 64 {
				l = append(l, v)
			}
		}
		return l
	case 10:
		m := map[string]any{}
		for {
			ct := r.u8()
			if ct == 0 {
				return m
			}
			k := r.str()
			m[k] = r.value(ct, k)
		}
	case 11:
		n := int(r.i32())
		if n > len(r.b)/4 {
			panic(errNBT)
		}
		r.take(n * 4)
		return nil
	case 12:
		n := int(r.i32())
		if n > len(r.b)/8 {
			panic(errNBT)
		}
		r.take(n * 8)
		return nil
	}
	panic(errNBT)
}

func parseNBT(b []byte, o binary.ByteOrder) (m map[string]any, names []span, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = errNBT
		}
	}()
	r := &nbtReader{b: b, o: o}
	if r.u8() != 10 {
		return nil, nil, errNBT
	}
	r.str()
	m = r.value(10, "").(map[string]any)
	return m, r.names, nil
}

func readLevelRaw(path string, edition string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if edition == Bedrock {
		if len(raw) < 9 {
			return nil, errNBT
		}
		return raw[8:], nil
	}
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(io.LimitReader(z, 256<<20))
	}
	return raw, nil
}

func order(edition string) binary.ByteOrder {
	if edition == Bedrock {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func readLevel(path, edition string) (map[string]any, error) {
	b, err := readLevelRaw(path, edition)
	if err != nil {
		return nil, err
	}
	m, _, err := parseNBT(b, order(edition))
	return m, err
}

// setLevelName rewrites only the LevelName string and leaves every other byte as it was.
func setLevelName(path, edition, name string) error {
	full, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b, err := readLevelRaw(path, edition)
	if err != nil {
		return err
	}
	o := order(edition)
	_, names, err := parseNBT(b, o)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	s := names[0]
	var out bytes.Buffer
	out.Write(b[:s.start])
	var l [2]byte
	o.PutUint16(l[:], uint16(len(name)))
	out.Write(l[:])
	out.WriteString(name)
	out.Write(b[s.end:])
	if _, _, err := parseNBT(out.Bytes(), o); err != nil {
		return err
	}
	var file bytes.Buffer
	if edition == Bedrock {
		file.Write(full[:4])
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], uint32(out.Len()))
		file.Write(n[:])
		file.Write(out.Bytes())
	} else {
		z := gzip.NewWriter(&file)
		z.Write(out.Bytes())
		z.Close()
	}
	return os.WriteFile(path, file.Bytes(), 0o644)
}

func num(m map[string]any, k string) (int64, bool) {
	v, ok := m[k].(int64)
	return v, ok
}
func sub(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}
