// Package ggufmeta reads selected GGUF metadata and computes the end of tensor data.
package ggufmeta

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type cachedMeta struct {
	size    int64
	modNano int64
	meta    Meta
}

var (
	metaCacheMu sync.RWMutex
	metaCache   = map[string]cachedMeta{}
)

// ggmlTypeBlock maps ggml type id -> (elements per block, bytes per block).
var ggmlTypeBlock = map[uint32][2]int64{
	0: {1, 4}, 1: {1, 2}, 2: {32, 18}, 3: {32, 20}, 6: {32, 22}, 7: {32, 24},
	8: {32, 34}, 9: {32, 36}, 10: {256, 84}, 11: {256, 110}, 12: {256, 144}, 13: {256, 176},
	14: {256, 210}, 15: {256, 292}, 16: {256, 66}, 17: {256, 74}, 18: {256, 98},
	19: {256, 50}, 20: {32, 18}, 21: {256, 110}, 22: {256, 82}, 23: {256, 136},
	24: {1, 1}, 25: {1, 2}, 26: {1, 4}, 27: {1, 8}, 28: {1, 8}, 29: {256, 56},
	30: {1, 2}, 34: {256, 54}, 35: {256, 66}, 39: {32, 17},
}

// Meta is a small read-only view of one GGUF file.
type Meta struct {
	Architecture     string
	ChatTemplates    []string
	Alignment        int64
	FileSize         int64
	DataStart        int64
	DataEnd          int64 // first byte after last tensor; 0 if unknown
	DataEndKnown     bool
	TensorRegionSize int64 // bytes from DataStart to DataEnd when known
}

func cloneMeta(m Meta) Meta {
	if len(m.ChatTemplates) > 0 {
		m.ChatTemplates = append([]string(nil), m.ChatTemplates...)
	}
	return m
}

func cacheKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

// ReadFile opens path and reads metadata, caching per-file results by path+size+mtime.
func ReadFile(path string) (Meta, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Meta{}, err
	}
	key := cacheKey(path)
	size := st.Size()
	modNano := st.ModTime().UnixNano()

	metaCacheMu.RLock()
	if hit, ok := metaCache[key]; ok && hit.size == size && hit.modNano == modNano {
		metaCacheMu.RUnlock()
		return cloneMeta(hit.meta), nil
	}
	metaCacheMu.RUnlock()

	f, err := os.Open(path)
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()
	meta, err := Read(f)
	if err != nil {
		return meta, err
	}

	metaCacheMu.Lock()
	metaCache[key] = cachedMeta{size: size, modNano: modNano, meta: cloneMeta(meta)}
	metaCacheMu.Unlock()
	return meta, nil
}

type bufFileReader struct {
	f   *os.File
	br  *bufio.Reader
	pos int64
	tmp [8]byte
}

func newBufFileReader(f *os.File) *bufFileReader {
	return &bufFileReader{f: f, br: bufio.NewReaderSize(f, 64<<10)}
}

func (r *bufFileReader) readFull(b []byte) error {
	n, err := io.ReadFull(r.br, b)
	r.pos += int64(n)
	return err
}

func (r *bufFileReader) u32() (uint32, error) {
	if err := r.readFull(r.tmp[:4]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(r.tmp[:4]), nil
}

func (r *bufFileReader) u64() (uint64, error) {
	if err := r.readFull(r.tmp[:8]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(r.tmp[:8]), nil
}

func (r *bufFileReader) skip(n int64) error {
	if n <= 0 {
		return nil
	}
	if n <= int64(r.br.Buffered()) {
		d, err := r.br.Discard(int(n))
		r.pos += int64(d)
		return err
	}
	target := r.pos + n
	if _, err := r.f.Seek(target, io.SeekStart); err != nil {
		return err
	}
	r.br.Reset(r.f)
	r.pos = target
	return nil
}

// Read parses a GGUF from f (must be positioned at start).
func Read(f *os.File) (Meta, error) {
	st, err := f.Stat()
	if err != nil {
		return Meta{}, err
	}
	fileLen := st.Size()
	meta := Meta{FileSize: fileLen, Alignment: 32}

	r := newBufFileReader(f)
	magic := make([]byte, 4)
	if err := r.readFull(magic); err != nil || string(magic) != "GGUF" {
		return meta, fmt.Errorf("not a GGUF file")
	}
	if _, err := r.u32(); err != nil {
		return meta, err
	}
	nT, err := r.u64()
	if err != nil {
		return meta, err
	}
	nKV, err := r.u64()
	if err != nil {
		return meta, err
	}

	readStr := func() (string, error) {
		n, err := r.u64()
		if err != nil {
			return "", err
		}
		if n > 1<<30 {
			return "", fmt.Errorf("string too long")
		}
		buf := make([]byte, n)
		if err := r.readFull(buf); err != nil {
			return "", err
		}
		return string(buf), nil
	}

	skipStr := func() error {
		n, err := r.u64()
		if err != nil {
			return err
		}
		if n > 1<<30 {
			return fmt.Errorf("string too long")
		}
		return r.skip(int64(n))
	}

	skipVal := func(t uint32) error {
		switch t {
		case 0, 1, 7:
			return r.skip(1)
		case 2, 3:
			return r.skip(2)
		case 4, 5, 6:
			return r.skip(4)
		case 10, 11, 12:
			return r.skip(8)
		case 8:
			return skipStr()
		case 9:
			et, err := r.u32()
			if err != nil {
				return err
			}
			cnt, err := r.u64()
			if err != nil {
				return err
			}
			if et == 8 {
				for k := uint64(0); k < cnt; k++ {
					if err := skipStr(); err != nil {
						return err
					}
				}
				return nil
			}
			eltSz := map[uint32]int64{0: 1, 1: 1, 7: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 10: 8, 11: 8, 12: 8}
			sz, ok := eltSz[et]
			if !ok {
				return fmt.Errorf("unknown array element type %d", et)
			}
			return r.skip(sz * int64(cnt))
		default:
			return fmt.Errorf("unknown value type %d", t)
		}
	}

	for i := uint64(0); i < nKV; i++ {
		key, err := readStr()
		if err != nil {
			return meta, err
		}
		vt, err := r.u32()
		if err != nil {
			return meta, err
		}
		switch {
		case vt == 8 && key == "general.architecture":
			s, err := readStr()
			if err != nil {
				return meta, err
			}
			meta.Architecture = s
		case vt == 8 && strings.Contains(key, "chat_template"):
			s, err := readStr()
			if err != nil {
				return meta, err
			}
			meta.ChatTemplates = append(meta.ChatTemplates, s)
		case key == "general.alignment" && vt == 4:
			a, err := r.u32()
			if err != nil {
				return meta, err
			}
			meta.Alignment = int64(a)
		default:
			if err := skipVal(vt); err != nil {
				return meta, err
			}
		}
	}

	type lastTensor struct {
		off uint64
		typ uint32
		dim []uint64
	}
	var last *lastTensor
	for i := uint64(0); i < nT; i++ {
		if err := skipStr(); err != nil {
			return meta, err
		}
		nd, err := r.u32()
		if err != nil {
			return meta, err
		}
		dims := make([]uint64, nd)
		for d := uint32(0); d < nd; d++ {
			dims[d], err = r.u64()
			if err != nil {
				return meta, err
			}
		}
		typ, err := r.u32()
		if err != nil {
			return meta, err
		}
		off, err := r.u64()
		if err != nil {
			return meta, err
		}
		if last == nil || off > last.off {
			last = &lastTensor{off: off, typ: typ, dim: dims}
		}
	}

	pos := r.pos
	dataStart := int64(math.Ceil(float64(pos)/float64(meta.Alignment))) * meta.Alignment
	meta.DataStart = dataStart

	if last != nil {
		if bpb, ok := ggmlTypeBlock[last.typ]; ok {
			n := int64(1)
			for _, d := range last.dim {
				n *= int64(d)
			}
			blocks := (n + bpb[0] - 1) / bpb[0]
			tensorBytes := blocks * bpb[1]
			end := dataStart + int64(last.off) + tensorBytes
			meta.DataEnd = end
			meta.DataEndKnown = true
			meta.TensorRegionSize = end - dataStart
		}
	}
	return meta, nil
}