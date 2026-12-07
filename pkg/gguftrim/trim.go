package gguftrim

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"janus/pkg/ggufmeta"
	"janus/pkg/modelcheck"
)

// TensorRegionHash is SHA-256 of bytes [DataStart, DataEnd) when DataEnd is known.
func TensorRegionHash(path string) (string, int64, error) {
	meta, err := ggufmeta.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	if !meta.DataEndKnown || meta.DataEnd <= meta.DataStart {
		return "", 0, fmt.Errorf("tensor region unknown")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	if _, err := f.Seek(meta.DataStart, io.SeekStart); err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n := meta.DataEnd - meta.DataStart
	if _, err := io.CopyN(h, f, n); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// TrimResult describes what happened when trailing bytes were removed.
type TrimResult struct {
	TrimmedBytes   int64
	Quarantined    bool
	QuarantinePath string
	TensorHash     string
}

// TrimFile removes bytes after the last tensor. Non-zero tails keep a full copy in modelsRoot\_quarantine.
func TrimFile(path, modelsRoot string) (TrimResult, error) {
	out := TrimResult{}
	meta, err := ggufmeta.ReadFile(path)
	if err != nil {
		return out, err
	}
	if !meta.DataEndKnown {
		return out, fmt.Errorf("cannot trim: tensor end unknown")
	}
	extra := meta.FileSize - meta.DataEnd
	beforeHash, _, err := TensorRegionHash(path)
	if err != nil {
		return out, err
	}
	if extra <= 0 {
		out.TensorHash = beforeHash
		return out, nil
	}

	nz, err := anyNonZeroRegion(path, meta.DataEnd, extra)
	if err != nil {
		return out, err
	}
	if nz {
		qpath, err := copyWithWhy(path, modelsRoot, fmt.Sprintf("%d bytes of non-zero data were found after the weights", extra))
		if err != nil {
			return out, err
		}
		out.Quarantined = true
		out.QuarantinePath = qpath
	}
	if err := os.Truncate(path, meta.DataEnd); err != nil {
		return out, err
	}
	out.TrimmedBytes = extra
	afterHash, _, err := TensorRegionHash(path)
	if err != nil {
		return out, err
	}
	if beforeHash != afterHash {
		return out, fmt.Errorf("tensor hash changed after trim (before %s after %s)", beforeHash, afterHash)
	}
	out.TensorHash = afterHash
	return out, nil
}

func copyWithWhy(path, modelsRoot, why string) (string, error) {
	q := modelcheck.QuarantineDir(modelsRoot)
	if err := os.MkdirAll(q, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(path)
	dest := filepath.Join(q, base)
	in, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	whyPath := dest + ".why.txt"
	_ = os.WriteFile(whyPath, []byte(why+"\n"), 0o644)
	return dest, nil
}

func anyNonZeroRegion(path string, start, n int64) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 4<<20)
	for done := int64(0); done < n; {
		want := n - done
		if want > int64(len(buf)) {
			want = int64(len(buf))
		}
		got, err := f.ReadAt(buf[:want], start+done)
		if got > 0 {
			for _, c := range buf[:got] {
				if c != 0 {
					return true, nil
				}
			}
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		if got == 0 {
			break
		}
		done += int64(got)
	}
	return false, nil
}