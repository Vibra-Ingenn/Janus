// Package hfhub searches Hugging Face for GGUF models and downloads them into Janus's models folder.
//
// Downloads go to "<name>.gguf.part" first and are renamed when complete, so the model scanner never
// lists a half-finished file. Pausing keeps the .part file; starting the same download again resumes it.
package hfhub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"janus/pkg/gguftrim"
	"janus/pkg/gpumem"
	"janus/pkg/modelcheck"
	"janus/pkg/vramfit"
)

// BaseURL is the Hugging Face site; tests point it at a local server.
var BaseURL = "https://huggingface.co"

var apiClient = &http.Client{Timeout: 20 * time.Second}

// Repo is one search result.
type Repo struct {
	ID           string `json:"id"`
	Downloads    int64  `json:"downloads"`
	Likes        int64  `json:"likes"`
	LastModified string `json:"last_modified"`
}

// File is one downloadable model. Split models (name-00001-of-00003.gguf) are one File with several Parts.
type File struct {
	Name       string            `json:"name"`
	Quant      string            `json:"quant"`
	Size       int64             `json:"size_bytes"`
	Parts      []string          `json:"parts"`
	PartSHA256 []string          `json:"part_sha256"` // parallel to parts; empty = no published hash
	Fit        string            `json:"fit"`         // "yes", "partly", "too_big"
	Best       bool              `json:"best"`
	partSHA    map[string]string `json:"-"`
	partSizes  map[string]int64  `json:"-"`
}

func token() string { return strings.TrimSpace(os.Getenv("HF_TOKEN")) }

func get(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if t := token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := apiClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach Hugging Face: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Hugging Face answered %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Search lists GGUF repositories matching q. sortBy is "downloads" (default), "newest" or "likes".
func Search(ctx context.Context, q, sortBy string) ([]Repo, error) {
	key := "downloads"
	switch sortBy {
	case "newest":
		key = "lastModified"
	case "likes":
		key = "likes"
	}
	v := url.Values{}
	v.Set("search", strings.TrimSpace(q))
	v.Set("filter", "gguf")
	v.Set("sort", key)
	v.Set("direction", "-1")
	v.Set("limit", "40")
	v.Add("expand[]", "downloads")
	v.Add("expand[]", "likes")
	v.Add("expand[]", "lastModified")
	var raw []struct {
		ID           string `json:"id"`
		Downloads    int64  `json:"downloads"`
		Likes        int64  `json:"likes"`
		LastModified string `json:"lastModified"`
	}
	if err := get(ctx, BaseURL+"/api/models?"+v.Encode(), &raw); err != nil {
		return nil, err
	}
	out := make([]Repo, 0, len(raw))
	for _, r := range raw {
		out = append(out, Repo{ID: r.ID, Downloads: r.Downloads, Likes: r.Likes, LastModified: r.LastModified})
	}
	return out, nil
}

// Files lists the GGUF models in a repository, marked against vramBytes (the graphics memory budget).
func Files(ctx context.Context, repo string, vramBytes int64) ([]File, error) {
	if !validRepo(repo) {
		return nil, errors.New("not a Hugging Face repository name")
	}
	var tree []struct {
		Type string `json:"type"`
		Path string `json:"path"`
		Size int64  `json:"size"`
		LFS  *struct {
			Size int64  `json:"size"`
			OID  string `json:"oid"`
		} `json:"lfs"`
	}
	if err := get(ctx, BaseURL+"/api/models/"+repo+"/tree/main?recursive=true", &tree); err != nil {
		return nil, err
	}
	byName := map[string]*fileBuild{}
	var order []string
	for _, e := range tree {
		if e.Type != "file" || !strings.HasSuffix(strings.ToLower(e.Path), ".gguf") {
			continue
		}
		size := e.Size
		sha := ""
		if e.LFS != nil && e.LFS.Size > 0 {
			size = e.LFS.Size
		}
		if e.LFS != nil && e.LFS.OID != "" {
			sha = strings.TrimPrefix(strings.TrimPrefix(e.LFS.OID, "sha256:"), "sha256:")
		}
		name := splitBase(e.Path)
		f, ok := byName[name]
		if !ok {
			f = &fileBuild{File: File{Name: name, Quant: quantOf(name)}, partSHA: map[string]string{}, partSizes: map[string]int64{}}
			byName[name] = f
			order = append(order, name)
		}
		f.Size += size
		f.Parts = append(f.Parts, e.Path)
		f.partSHA[e.Path] = sha
		f.partSizes[e.Path] = size
	}
	files := make([]File, 0, len(order))
	for _, n := range order {
		f := byName[n]
		sort.Strings(f.Parts)
		if isHelperFile(f.Name) {
			continue
		}
		f.Fit = Fit(f.Size, vramBytes)
		out := f.File
		out.partSHA = f.partSHA
		out.partSizes = f.partSizes
		out.PartSHA256 = make([]string, 0, len(f.Parts))
		for _, p := range f.Parts {
			out.PartSHA256 = append(out.PartSHA256, f.partSHA[p])
		}
		files = append(files, out)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Size > files[j].Size })
	markBestForPC(files)
	return files, nil
}

func quantQualityScore(quant string) int {
	q := strings.ToUpper(quant)
	switch {
	case strings.Contains(q, "F16") || strings.Contains(q, "BF16"):
		return 95
	case strings.Contains(q, "Q8"):
		return 85
	case strings.Contains(q, "Q6"):
		return 75
	case strings.Contains(q, "Q5"):
		return 65
	case strings.Contains(q, "Q4"):
		return 55
	case strings.Contains(q, "Q3") || strings.Contains(q, "IQ3"):
		return 35
	case strings.Contains(q, "Q2") || strings.Contains(q, "IQ2"):
		return 15
	default:
		return 40
	}
}

func markBestForPC(files []File) {
	best := -1
	bestScore := -1
	var bestSize int64
	for i, f := range files {
		if f.Fit != "yes" {
			continue
		}
		score := quantQualityScore(f.Quant)
		if score > bestScore || (score == bestScore && f.Size > bestSize) {
			bestScore = score
			bestSize = f.Size
			best = i
		}
	}
	if best >= 0 {
		files[best].Best = true
	}
}

type fileBuild struct {
	File
	partSHA   map[string]string
	partSizes map[string]int64
}

// Fit says whether a model file runs fully on the graphics card ("yes"), needs some of it on the CPU
// ("partly"), or is too big to be practical ("too_big"). About 1.5 GB is kept back for the context.
// The rule lives in pkg/vramfit so the server and the screen use one function.
func Fit(fileBytes, vramBytes int64) string {
	return vramfit.Fit(fileBytes, vramBytes)
}

// VRAMBudgetBytes reads the same graphics memory budget the rest of Janus uses.
// Linux counts every nvidia-smi card. When that scan is empty, the Windows per-card probe is used.
func VRAMBudgetBytes() int64 {
	vramfit.Warm()
	if len(gpumem.ScanGPUs()) > 0 {
		return gpumem.SplitVRAMBudgetBytes()
	}
	if n := vramfit.BudgetBytes(); n > 0 {
		return n
	}
	return gpumem.SplitVRAMBudgetBytes()
}

func validRepo(repo string) bool {
	parts := strings.Split(repo, "/")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `\:?#%`) {
			return false
		}
	}
	return true
}

// splitBase turns "dir/Model-Q4_K_M-00001-of-00003.gguf" into "Model-Q4_K_M.gguf".
func splitBase(p string) string {
	name := filepath.Base(filepath.FromSlash(p))
	lower := strings.ToLower(name)
	if i := strings.LastIndex(lower, "-of-"); i > 6 && strings.HasSuffix(lower, ".gguf") {
		if j := strings.LastIndex(lower[:i], "-"); j > 0 && i-j == 6 {
			return name[:j] + ".gguf"
		}
	}
	return name
}

func quantOf(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	up := strings.ToUpper(base)
	for _, sep := range []string{"-", ".", "_"} {
		if i := strings.LastIndex(up, sep+"Q"); i >= 0 {
			return base[i+1:]
		}
		if i := strings.LastIndex(up, sep+"IQ"); i >= 0 {
			return base[i+1:]
		}
	}
	for _, q := range []string{"F16", "BF16", "F32"} {
		if strings.HasSuffix(up, q) {
			return q
		}
	}
	return base
}

// isHelperFile skips vision projectors and similar add-on files that aren't models on their own.
func isHelperFile(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "mmproj") || strings.Contains(l, "-mmproj")
}

// ---- downloads ----

// Job is one download, as the console sees it.
type Job struct {
	ID              string   `json:"id"`
	Repo            string   `json:"repo"`
	Name            string   `json:"name"`
	Done            int64    `json:"done_bytes"`
	Total           int64    `json:"total_bytes"`
	Speed           int64    `json:"bytes_per_sec"`
	State           string   `json:"state"` // downloading, paused, done, cancelled, failed
	Error           string   `json:"error,omitempty"`
	Info            string   `json:"info,omitempty"`
	Path            string   `json:"path,omitempty"`
	PublishedSHA256 string   `json:"published_sha256,omitempty"`
	PartSHA256      []string `json:"part_sha256,omitempty"`
	parts           []string
	partSHA         map[string]string
	partSizes       map[string]int64
	destDir         string
	cancel          context.CancelFunc
	keepParts       bool
	strictSHA       bool
}

// Manager runs downloads one file at a time per job, several jobs at once.
type Manager struct {
	mu   sync.Mutex
	jobs map[string]*Job
	dl   *http.Client
}

func NewManager() *Manager {
	return &Manager{jobs: map[string]*Job{}, dl: &http.Client{Timeout: 0}}
}

func jobID(repo, name string) string { return repo + "/" + name }

func cloneStrMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneIntMap(in map[string]int64) map[string]int64 {
	if len(in) == 0 {
		return map[string]int64{}
	}
	out := make(map[string]int64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Resume continues a paused or failed download without calling Hugging Face again.
func (m *Manager) Resume(id string) (*Job, error) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("no download with id %q", id)
	}
	switch j.State {
	case "downloading":
		m.mu.Unlock()
		return j, nil
	case "paused", "failed":
		// fall through
	case "done":
		m.mu.Unlock()
		return j, nil
	default:
		m.mu.Unlock()
		return nil, fmt.Errorf("download is %s; nothing to resume", j.State)
	}
	if j.cancel != nil {
		// stale cancel from pause; replaced below
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.State = "downloading"
	j.Error = ""
	j.Info = ""
	j.keepParts = false
	j.Speed = 0
	if j.partSHA == nil {
		j.partSHA = map[string]string{}
	}
	if j.partSizes == nil {
		j.partSizes = map[string]int64{}
	}
	m.mu.Unlock()
	go m.run(ctx, j)
	return j, nil
}

// Start begins (or resumes) downloading a model into destDir.
func (m *Manager) Start(repo string, f File, destDir string) (*Job, error) {
	if !validRepo(repo) {
		return nil, errors.New("not a Hugging Face repository name")
	}
	if len(f.Parts) == 0 {
		return nil, errors.New("no files to download")
	}
	for _, p := range f.Parts {
		if strings.Contains(p, "..") || !strings.HasSuffix(strings.ToLower(p), ".gguf") {
			return nil, errors.New("unexpected file name")
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	finalPath := filepath.Join(destDir, f.Name)
	if st, err := os.Stat(finalPath); err == nil && st.Size() > 0 {
		return nil, errors.New("Already on this PC")
	}
	id := jobID(repo, f.Name)
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		switch j.State {
		case "downloading":
			m.mu.Unlock()
			return j, nil
		case "paused", "failed":
			j.Total = f.Size
			j.parts = append([]string(nil), f.Parts...)
			applyFileHashes(j, f)
			m.mu.Unlock()
			return m.Resume(id)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{
		ID: id, Repo: repo, Name: f.Name, Total: f.Size, State: "downloading",
		parts: append([]string(nil), f.Parts...), destDir: destDir, cancel: cancel,
	}
	applyFileHashes(j, f)
	m.jobs[id] = j
	m.mu.Unlock()
	go m.run(ctx, j)
	return j, nil
}

func applyFileHashes(j *Job, f File) {
	j.partSHA = cloneStrMap(f.partSHA)
	j.partSizes = cloneIntMap(f.partSizes)
	if j.partSHA == nil {
		j.partSHA = map[string]string{}
	}
	if j.partSizes == nil {
		j.partSizes = map[string]int64{}
	}
	for i, p := range f.Parts {
		if i < len(f.PartSHA256) && strings.TrimSpace(f.PartSHA256[i]) != "" {
			j.partSHA[p] = strings.TrimSpace(f.PartSHA256[i])
		}
	}
	shas := make([]string, 0, len(f.Parts))
	for _, p := range f.Parts {
		shas = append(shas, j.partSHA[p])
	}
	j.PartSHA256 = shas
	j.PublishedSHA256 = ""
	if len(shas) > 0 {
		j.PublishedSHA256 = shas[0]
	}
	j.strictSHA = false
	for _, s := range f.PartSHA256 {
		if strings.TrimSpace(s) != "" {
			j.strictSHA = true
			break
		}
	}
}

func looksLikeGGUF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 4)
	n, err := io.ReadFull(f, buf)
	return err == nil && n == 4 && string(buf) == "GGUF"
}

func partDest(dir, part string) string {
	return filepath.Join(dir, filepath.Base(filepath.FromSlash(part)))
}

func (j *Job) doneBytesOnDisk(dataDir string) int64 {
	dir := dataDir
	if len(j.parts) > 1 {
		dir = filepath.Join(dataDir, strings.TrimSuffix(j.Name, filepath.Ext(j.Name)))
	}
	var sum int64
	for _, part := range j.parts {
		dest := partDest(dir, part)
		if st, err := os.Stat(dest); err == nil {
			sum += st.Size()
			continue
		}
		if st, err := os.Stat(dest + ".part"); err == nil {
			sum += st.Size()
		}
	}
	return sum
}

func verifyPartFile(path string, expectedSize int64, shaHex string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if expectedSize > 0 && st.Size() != expectedSize {
		return fmt.Errorf("file size is %d bytes, expected %d", st.Size(), expectedSize)
	}
	if shaHex == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimPrefix(shaHex, "sha256:")) {
		return fmt.Errorf("checksum did not match")
	}
	return nil
}

func (m *Manager) run(ctx context.Context, j *Job) {
	dir := j.destDir
	if len(j.parts) > 1 {
		dir = filepath.Join(j.destDir, strings.TrimSuffix(j.Name, filepath.Ext(j.Name)))
		_ = os.MkdirAll(dir, 0o755)
	}
	m.setDone(j, j.doneBytesOnDisk(j.destDir), 0)
	var first string
	var doneBefore int64
	for i, part := range j.parts {
		dest := filepath.Join(dir, filepath.Base(filepath.FromSlash(part)))
		if i == 0 {
			first = dest
		}
		n, err := m.fetch(ctx, j, part, dest, doneBefore)
		doneBefore += n
		if err != nil {
			m.mu.Lock()
			switch {
			case errors.Is(ctx.Err(), context.Canceled) && j.keepParts:
				j.State = "paused"
			case errors.Is(ctx.Err(), context.Canceled):
				j.State = "cancelled"
				removeParts(dir, j.parts)
			default:
				pct := 0
				if j.Total > 0 {
					pct = int(j.Done * 100 / j.Total)
				}
				j.State = "failed"
				j.Error = fmt.Sprintf("The download stopped at %d%%.", pct)
				if err != nil && !strings.Contains(err.Error(), "stopped at") {
					j.Error = j.Error + " " + err.Error()
				}
			}
			j.Speed = 0
			m.mu.Unlock()
			return
		}
	}
	m.mu.Lock()
	j.State, j.Speed, j.Done, j.Path = "done", 0, j.Total, first
	m.mu.Unlock()
}

// fetch downloads one file to dest via dest+".part", resuming a partial file. It returns the file's size.
func (m *Manager) fetch(ctx context.Context, j *Job, part, dest string, doneBefore int64) (int64, error) {
	expected := j.partSizes[part]
	sha := j.partSHA[part]

	if st, err := os.Stat(dest); err == nil {
		if err := verifyPartFile(dest, expected, sha); err != nil {
			_ = os.Remove(dest)
		} else {
			m.setDone(j, doneBefore+st.Size(), 0)
			return st.Size(), nil
		}
	}

	restartFromScratch := func(reason string) (int64, error) {
		tmp := dest + ".part"
		_ = os.Remove(tmp)
		m.mu.Lock()
		if reason != "" {
			j.Info = reason
		}
		savedSHA := j.partSHA[part]
		j.partSHA[part] = ""
		m.mu.Unlock()
		got, err := m.fetchOnce(ctx, j, part, dest, doneBefore, 0)
		m.mu.Lock()
		if savedSHA != "" && j.partSHA[part] == "" {
			j.partSHA[part] = savedSHA
		}
		m.mu.Unlock()
		return got, err
	}

	tmp := dest + ".part"
	var have int64
	if st, err := os.Stat(tmp); err == nil {
		have = st.Size()
		if expected > 0 && have > expected {
			return restartFromScratch("The partial file looked wrong; download restarted from the beginning.")
		}
	}

	got, err := m.fetchOnce(ctx, j, part, dest, doneBefore, have)
	if err != nil {
		msg := err.Error()
		lower := strings.ToLower(msg)
		if strings.Contains(msg, "Hash does not match") || strings.Contains(msg, "download blocked") {
			return got, err
		}
		if j.strictSHA && (strings.Contains(lower, "checksum") || strings.Contains(lower, "file size")) {
			return got, err
		}
		if strings.Contains(lower, "checksum") || strings.Contains(lower, "file size") {
			return restartFromScratch("The partial file did not match the server; download restarted from the beginning.")
		}
		return got, err
	}
	return got, nil
}

func (m *Manager) fetchOnce(ctx context.Context, j *Job, part, dest string, doneBefore, have int64) (int64, error) {
	expected := j.partSizes[part]
	sha := j.partSHA[part]
	tmp := dest + ".part"

	u := BaseURL + "/" + j.Repo + "/resolve/main/" + escapePath(part)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return have, err
	}
	if t := token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := m.dl.Do(req)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		if have > 0 {
			_ = os.Remove(tmp)
			have = 0
			m.mu.Lock()
			j.Info = "The server sent the whole file again; download restarted from the beginning."
			m.mu.Unlock()
		}
		flags |= os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		if expected > 0 && have >= expected {
			if err := verifyPartFile(tmp, expected, ""); err == nil {
				if sha != "" {
					if err := verifyPartFile(tmp, expected, sha); err != nil {
						_ = os.Remove(tmp)
						return have, err
					}
				}
				if err := os.Rename(tmp, dest); err != nil {
					return have, err
				}
				m.setDone(j, doneBefore+expected, 0)
				return expected, nil
			}
		}
		_ = os.Remove(tmp)
		return have, fmt.Errorf("Hugging Face refused to continue this download (HTTP 416)")
	case http.StatusUnauthorized, http.StatusForbidden:
		return have, errors.New("this model needs a Hugging Face token (Settings > Hugging Face token) and its licence accepted on huggingface.co")
	default:
		return have, fmt.Errorf("Hugging Face answered %s", resp.Status)
	}

	out, err := os.OpenFile(tmp, flags, 0o644)
	if err != nil {
		return have, err
	}
	buf := make([]byte, 512*1024)
	got := have
	tick, mark := time.Now(), got
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return got, werr
			}
			got += int64(n)
		}
		if el := time.Since(tick); el >= time.Second {
			m.setDone(j, doneBefore+got, int64(float64(got-mark)/el.Seconds()))
			tick, mark = time.Now(), got
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return got, rerr
		}
	}
	if err := out.Close(); err != nil {
		return got, err
	}
	if err := verifyPartFile(tmp, expected, sha); err != nil {
		if j.strictSHA && sha != "" && strings.Contains(strings.ToLower(err.Error()), "checksum") {
			expect := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sha), "sha256:"))
			why := fmt.Sprintf("Hash does not match — not used.\nExpected: %s\n", expect)
			if _, qerr := modelcheck.MoveToQuarantine(tmp, j.destDir, why); qerr != nil {
				_ = os.Remove(tmp)
			}
			return got, errors.New("Hash does not match - not used")
		}
		return got, err
	}
	if looksLikeGGUF(tmp) {
		check := modelcheck.CheckFile(tmp)
		if check.Verdict == modelcheck.VerdictBlocked {
			why := check.Detail
			if check.Err != "" {
				why = check.Err
			}
			if _, qerr := modelcheck.MoveToQuarantine(tmp, j.destDir, why); qerr != nil {
				_ = os.Remove(tmp)
			}
			detail := check.Detail
			if detail == "" {
				detail = check.Err
			}
			return got, fmt.Errorf("download blocked: %s", detail)
		}
		if _, trimErr := gguftrim.TrimFile(tmp, j.destDir); trimErr != nil {
			_ = os.Remove(tmp)
			return got, trimErr
		}
		if err := os.Rename(tmp, dest); err != nil {
			return got, err
		}
		if store, serr := modelcheck.OpenStore(j.destDir); serr == nil {
			_ = store.Put(dest, check)
		}
		m.setDone(j, doneBefore+got, 0)
		return got, nil
	}
	if err := os.Rename(tmp, dest); err != nil {
		return got, err
	}
	m.setDone(j, doneBefore+got, 0)
	return got, nil
}

func (m *Manager) setDone(j *Job, done, speed int64) {
	m.mu.Lock()
	j.Done, j.Speed = done, speed
	m.mu.Unlock()
}

func escapePath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func removeParts(dir string, parts []string) {
	for _, p := range parts {
		_ = os.Remove(filepath.Join(dir, filepath.Base(filepath.FromSlash(p))+".part"))
	}
}

// Pause stops a download and keeps what was downloaded; Start resumes it.
func (m *Manager) Pause(id string) bool { return m.stop(id, true) }

// Cancel stops a download and removes the partial file.
func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	if ok && j.State == "paused" {
		j.State = "cancelled"
		removeParts(j.destDir, j.parts)
		if len(j.parts) > 1 {
			removeParts(filepath.Join(j.destDir, strings.TrimSuffix(j.Name, filepath.Ext(j.Name))), j.parts)
		}
		m.mu.Unlock()
		return true
	}
	m.mu.Unlock()
	return m.stop(id, false)
}

func (m *Manager) stop(id string, keep bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok || j.State != "downloading" {
		return false
	}
	j.keepParts = keep
	j.cancel()
	return true
}

// Jobs returns every download this session, newest state first.
func (m *Manager) Jobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, *j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}
