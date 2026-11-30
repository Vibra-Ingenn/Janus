package engine

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

const ggufMagic = 0x46554747 // "GGUF"

// GGUFBlockCount reads transformer block count from GGUF metadata only (no weights).
// Looks for keys ending in ".block_count" (e.g. llama.block_count, gemma3.block_count).
func GGUFBlockCount(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	var magic uint32
	if err := binary.Read(f, binary.LittleEndian, &magic); err != nil {
		return 0, err
	}
	if magic != ggufMagic {
		return 0, fmt.Errorf("not a GGUF file")
	}
	var version uint32
	if err := binary.Read(f, binary.LittleEndian, &version); err != nil {
		return 0, err
	}
	if version < 2 {
		return 0, fmt.Errorf("unsupported GGUF version %d", version)
	}
	var tensorCount uint64
	if err := binary.Read(f, binary.LittleEndian, &tensorCount); err != nil {
		return 0, err
	}
	var kvCount uint64
	if err := binary.Read(f, binary.LittleEndian, &kvCount); err != nil {
		return 0, err
	}

	blockCount := 0
	for i := uint64(0); i < kvCount; i++ {
		key, err := readGGUFString(f)
		if err != nil {
			return 0, err
		}
		var vtype uint32
		if err := binary.Read(f, binary.LittleEndian, &vtype); err != nil {
			return 0, err
		}
		val, err := skipGGUFValue(f, vtype)
		if err != nil {
			return 0, err
		}
		if len(key) > len(".block_count") && key[len(key)-len(".block_count"):] == ".block_count" {
			switch n := val.(type) {
			case uint32:
				if n > 0 {
					blockCount = int(n)
				}
			case uint64:
				if n > 0 {
					blockCount = int(n)
				}
			case int32:
				if n > 0 {
					blockCount = int(n)
				}
			}
		}
	}
	if blockCount == 0 {
		return 0, fmt.Errorf("block_count not found in metadata")
	}
	return blockCount, nil
}

func readGGUFString(r io.Reader) (string, error) {
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", err
	}
	if n > 1<<20 {
		return "", fmt.Errorf("gguf string too large")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func skipGGUFValue(r io.Reader, vtype uint32) (any, error) {
	switch vtype {
	case 4: // UINT32
		var v uint32
		err := binary.Read(r, binary.LittleEndian, &v)
		return v, err
	case 5: // INT32
		var v int32
		err := binary.Read(r, binary.LittleEndian, &v)
		return v, err
	case 6: // FLOAT32
		var v float32
		err := binary.Read(r, binary.LittleEndian, &v)
		return v, err
	case 7: // BOOL
		var v uint8
		err := binary.Read(r, binary.LittleEndian, &v)
		return v != 0, err
	case 8: // STRING
		s, err := readGGUFString(r)
		return s, err
	case 9: // ARRAY
		var elemType uint32
		var count uint64
		if err := binary.Read(r, binary.LittleEndian, &elemType); err != nil {
			return nil, err
		}
		if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
			return nil, err
		}
		for j := uint64(0); j < count; j++ {
			if _, err := skipGGUFValue(r, elemType); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case 10: // UINT64
		var v uint64
		err := binary.Read(r, binary.LittleEndian, &v)
		return v, err
	case 11: // INT64
		var v int64
		err := binary.Read(r, binary.LittleEndian, &v)
		return v, err
	default:
		return nil, fmt.Errorf("unknown gguf value type %d", vtype)
	}
}
