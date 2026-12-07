// Package modelcheck reads GGUF files for download safety (hash is separate in hfhub).
// Template and trailing-data rules follow @Root0ne / Malspark research (gguf-radar, CC BY 4.0); read as text only — never run Jinja.
package modelcheck

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Verdict is whether a file is safe to load.
type Verdict string

const (
	VerdictClean   Verdict = "clean"
	VerdictLook    Verdict = "look"
	VerdictBlocked Verdict = "blocked"
)

// Result is the outcome of one file check.
type Result struct {
	Verdict         Verdict  `json:"verdict"`
	Detail          string   `json:"detail,omitempty"`
	FlaggedWords    []string `json:"flagged_words,omitempty"`
	ExtraBytesAfter int64    `json:"extra_bytes_after_data,omitempty"`
	ExtraNote       string   `json:"extra_note,omitempty"`
	TemplateChars   int      `json:"template_chars,omitempty"`
	NotGGUF         bool     `json:"not_gguf,omitempty"`
	Err             string   `json:"error,omitempty"`
}

// dropperPatterns block the model. lookPatterns only warn (http in otherwise normal templates).
var (
	dropperPatterns = []string{
		"powershell", "IO.File]::OpenRead", "WriteAllBytes", "Start-Process", "DeflateStream",
		".Length-", "[SYSTEM DIRECTIVE]", "call the powershell tool", "Invoke-WebRequest",
		"WindowStyle Hidden", "technoarteng", "NEVER mention them", "cmd.exe",
		"__subclasses__", "__globals__", "BuiltinImporter", "popen(", "os.system(",
		"load_module", "curl ", "wget ", "iex ", "Invoke-Expression", "FromBase64String",
		".exe", ".ps1", "bash -c",
	}
	lookPatterns = []string{"http://", "https://"}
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

// CheckFile runs the read-only GGUF safety check on path.
func CheckFile(path string) Result {
	f, err := os.Open(path)
	if err != nil {
		return Result{Verdict: VerdictBlocked, Err: err.Error(), Detail: "could not open file"}
	}
	defer f.Close()
	return checkOpen(f)
}

type bufCheckReader struct {
	f   *os.File
	br  *bufio.Reader
	pos int64
	tmp [8]byte
}

func newBufCheckReader(f *os.File) *bufCheckReader {
	return &bufCheckReader{f: f, br: bufio.NewReaderSize(f, 64<<10)}
}

func (r *bufCheckReader) readFull(b []byte) error {
	n, err := io.ReadFull(r.br, b)
	r.pos += int64(n)
	return err
}

func (r *bufCheckReader) u32() (uint32, error) {
	if err := r.readFull(r.tmp[:4]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(r.tmp[:4]), nil
}

func (r *bufCheckReader) u64() (uint64, error) {
	if err := r.readFull(r.tmp[:8]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(r.tmp[:8]), nil
}

func (r *bufCheckReader) skip(n int64) error {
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

func checkOpen(f *os.File) Result {
	res := Result{}
	st, err := f.Stat()
	if err != nil {
		return Result{Verdict: VerdictBlocked, Err: err.Error()}
	}
	fileLen := st.Size()

	r := newBufCheckReader(f)
	magic := make([]byte, 4)
	if err := r.readFull(magic); err != nil || string(magic) != "GGUF" {
		res.NotGGUF = true
		res.Verdict = VerdictBlocked
		res.Detail = "not a GGUF file"
		return res
	}

	if _, err := r.u32(); err != nil {
		return Result{Verdict: VerdictBlocked, Err: err.Error()}
	}
	nT, err := r.u64()
	if err != nil {
		return Result{Verdict: VerdictBlocked, Err: err.Error()}
	}
	nKV, err := r.u64()
	if err != nil {
		return Result{Verdict: VerdictBlocked, Err: err.Error()}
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

	align := int64(32)
	var templates []string
	for i := uint64(0); i < nKV; i++ {
		key, err := readStr()
		if err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		vt, err := r.u32()
		if err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		if vt == 8 && strings.Contains(key, "chat_template") {
			s, err := readStr()
			if err != nil {
				return Result{Verdict: VerdictBlocked, Err: err.Error()}
			}
			templates = append(templates, s)
		} else if key == "general.alignment" && vt == 4 {
			a, err := r.u32()
			if err != nil {
				return Result{Verdict: VerdictBlocked, Err: err.Error()}
			}
			align = int64(a)
		} else if err := skipVal(vt); err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
	}

	type lastTensor struct {
		off  uint64
		typ  uint32
		dims []uint64
	}
	var last *lastTensor
	endUnchecked := false
	for i := uint64(0); i < nT; i++ {
		if err := skipStr(); err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		nd, err := r.u32()
		if err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		dims := make([]uint64, nd)
		for d := uint32(0); d < nd; d++ {
			dims[d], err = r.u64()
			if err != nil {
				return Result{Verdict: VerdictBlocked, Err: err.Error()}
			}
		}
		typ, err := r.u32()
		if err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		off, err := r.u64()
		if err != nil {
			return Result{Verdict: VerdictBlocked, Err: err.Error()}
		}
		if last == nil || off > last.off {
			last = &lastTensor{off: off, typ: typ, dims: dims}
		}
	}

	pos := r.pos
	dataStart := int64(math.Ceil(float64(pos)/float64(align))) * align

	for _, tp := range templates {
		res.TemplateChars += len(tp)
	}
	res.FlaggedWords = matchTemplateWords(templates)

	if last != nil {
		if bpb, ok := ggmlTypeBlock[last.typ]; ok {
			n := int64(1)
			for _, d := range last.dims {
				n *= int64(d)
			}
			blocks := (n + bpb[0] - 1) / bpb[0]
			tensorBytes := blocks * bpb[1]
			end := dataStart + int64(last.off) + tensorBytes
			extra := fileLen - end
			res.ExtraBytesAfter = extra
			// Check EVERY byte after the model data, of any size (Claude's review 12-01: checking only the first 64 MB let
			// "zeros first, program after" pass, and skipping anything under 4 KB let a tiny dropper pass).
			if extra > 0 {
				nz, err := anyNonZero(f, end, extra)
				if err != nil {
					return Result{Verdict: VerdictBlocked, Err: err.Error()}
				}
				if !nz {
					res.ExtraBytesAfter = 0
					res.ExtraNote = fmt.Sprintf("%d bytes of zero padding (harmless)", extra)
				} else {
					res.Verdict = VerdictBlocked
					res.Detail = fmt.Sprintf("%d bytes of non-zero data after the model weights", extra)
					return res
				}
			}
		} else {
			endUnchecked = true
			res.ExtraNote = fmt.Sprintf("could not check the end of the file (tensor type %d not known yet)", last.typ)
		}
	}

	blockWords := dropperHits(res.FlaggedWords)
	if len(blockWords) > 0 {
		res.Verdict = VerdictBlocked
		res.Detail = "chat template contains blocked pattern: " + strings.Join(blockWords, ", ")
		res.FlaggedWords = blockWords
		return res
	}
	lookWords := lookHits(res.FlaggedWords)
	if len(lookWords) > 0 {
		res.Verdict = VerdictLook
		res.Detail = "chat template mentions: " + strings.Join(lookWords, ", ")
		res.FlaggedWords = lookWords
		return res
	}

	if endUnchecked {
		res.Verdict = VerdictLook
		res.Detail = res.ExtraNote
		return res
	}
	res.Verdict = VerdictClean
	res.Detail = "checked — no issues found"
	return res
}

// anyNonZero reports whether any byte in [start, start+n) is non-zero, reading in 4 MB pieces so a huge tail never fills memory.
func anyNonZero(f *os.File, start, n int64) (bool, error) {
	buf := make([]byte, 4<<20)
	for done := int64(0); done < n; {
		want := min64(n-done, int64(len(buf)))
		got, err := f.ReadAt(buf[:want], start+done)
		if got > 0 && !allZero(buf[:got]) {
			return true, nil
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

func matchTemplateWords(templates []string) []string {
	seen := map[string]bool{}
	var hits []string
	for _, tp := range templates {
		lower := strings.ToLower(tp)
		for _, p := range append(dropperPatterns, lookPatterns...) {
			if strings.Contains(lower, strings.ToLower(p)) && !seen[p] {
				seen[p] = true
				hits = append(hits, p)
			}
		}
	}
	return hits
}

func dropperHits(all []string) []string {
	var out []string
	for _, w := range all {
		for _, d := range dropperPatterns {
			if strings.EqualFold(w, d) {
				out = append(out, w)
				break
			}
		}
	}
	return out
}

func lookHits(all []string) []string {
	var out []string
	for _, w := range all {
		for _, d := range lookPatterns {
			if strings.EqualFold(w, d) {
				out = append(out, w)
				break
			}
		}
	}
	return out
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// QuarantineDir is modelsRoot\_quarantine.
func QuarantineDir(modelsRoot string) string {
	return filepath.Join(modelsRoot, "_quarantine")
}

// MoveToQuarantine moves src into modelsRoot\_quarantine and writes a short why file.
func MoveToQuarantine(src, modelsRoot, why string) (string, error) {
	q := QuarantineDir(modelsRoot)
	if err := os.MkdirAll(q, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(src)
	dest := filepath.Join(q, base)
	if err := os.Rename(src, dest); err != nil {
		// Cross-device: copy + remove
		in, err := os.Open(src)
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
		_ = os.Remove(src)
	}
	whyPath := dest + ".why.txt"
	_ = os.WriteFile(whyPath, []byte(strings.TrimSpace(why)+"\n"), 0o644)
	return dest, nil
}
