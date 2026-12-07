package modelcheck

import (
	"encoding/binary"
	"io"
	"math"
	"os"
)

// WriteMinimalGGUF builds a tiny valid GGUF with one F32 tensor (for tests and fixtures).
func WriteMinimalGGUF(path string, chatTemplate string, tail []byte) error {
	return WriteMinimalGGUFArch(path, "", chatTemplate, tail)
}

// WriteMinimalGGUFArch also sets general.architecture when arch is non-empty.
func WriteMinimalGGUFArch(path, arch, chatTemplate string, tail []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	wU32 := func(v uint32) error { return binary.Write(f, binary.LittleEndian, v) }
	wU64 := func(v uint64) error { return binary.Write(f, binary.LittleEndian, v) }
	wStr := func(s string) error {
		if err := wU64(uint64(len(s))); err != nil {
			return err
		}
		_, err := f.WriteString(s)
		return err
	}

	if _, err := f.WriteString("GGUF"); err != nil {
		return err
	}
	if err := wU32(3); err != nil {
		return err
	}
	nKV := uint64(1)
	if chatTemplate != "" {
		nKV++
	}
	if arch != "" {
		nKV++
	}
	if err := wU64(1); err != nil {
		return err
	}
	if err := wU64(nKV); err != nil {
		return err
	}
	if err := wStr("general.alignment"); err != nil {
		return err
	}
	if err := wU32(4); err != nil {
		return err
	}
	if err := wU32(32); err != nil {
		return err
	}
	if arch != "" {
		if err := wStr("general.architecture"); err != nil {
			return err
		}
		if err := wU32(8); err != nil {
			return err
		}
		if err := wStr(arch); err != nil {
			return err
		}
	}
	if chatTemplate != "" {
		if err := wStr("tokenizer.chat_template"); err != nil {
			return err
		}
		if err := wU32(8); err != nil {
			return err
		}
		if err := wStr(chatTemplate); err != nil {
			return err
		}
	}
	if err := wStr("dummy.weight"); err != nil {
		return err
	}
	if err := wU32(1); err != nil {
		return err
	}
	if err := wU64(1); err != nil {
		return err
	}
	if err := wU32(0); err != nil {
		return err
	}
	if err := wU64(0); err != nil {
		return err
	}
	pos, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	align := int64(32)
	dataStart := int64(math.Ceil(float64(pos)/float64(align))) * align
	if pad := dataStart - pos; pad > 0 {
		if _, err := f.Write(make([]byte, pad)); err != nil {
			return err
		}
	}
	if _, err := f.Write([]byte{0, 0, 0, 0}); err != nil {
		return err
	}
	if len(tail) > 0 {
		if _, err := f.Write(tail); err != nil {
			return err
		}
	}
	return nil
}
