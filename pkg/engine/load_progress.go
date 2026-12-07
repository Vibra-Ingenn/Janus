package engine

import (
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"

	"janus/pkg/bridge"
)

// ErrLoadCancelled is returned when a load is stopped by the user.
var ErrLoadCancelled = fmt.Errorf("janus/engine: model load cancelled")

const (
	modelProgressCBOffset   = 48 // b12973 offsetof(llama_model_params, progress_callback); 40 is tensor_split
	modelProgressDataOffset = 56
)

// LoadingStatus is reported on GET /engine/status while a model is loading.
type LoadingStatus struct {
	Active     bool   `json:"active"`
	Path       string `json:"path,omitempty"`
	BytesDone  int64  `json:"bytes_done"`
	BytesTotal int64  `json:"bytes_total"`
	Started    string `json:"started,omitempty"`
	ETAsec     float64 `json:"eta_sec,omitempty"`
}

var (
	loadCancel      atomic.Bool
	progressMu      sync.Mutex
	progressActive  bool
	progressPath    string
	progressDone    int64
	progressTotal   int64
	progressStarted time.Time
	progressUseCB   bool
	progressSpeed   float64 // bytes per second (measured)

	progressCBOnce sync.Once
	progressCBPtr  uintptr
)

func initProgressCallback() {
	progressCBOnce.Do(func() {
		progressCBPtr = purego.NewCallback(llamaProgressGo)
	})
}

// llamaProgressGo is invoked from llama.cpp during weight loads.
// Newer builds treat a non-zero return as "cancel load".
func llamaProgressGo(progress float32, _ uintptr) uintptr {
	if loadCancel.Load() {
		return 1
	}
	total := progressTotal
	var done int64
	if total > 0 {
		done = int64(float64(total) * float64(progress))
	} else {
		done = int64(float64(progress) * float64(1<<30))
	}
	recordProgressBytes(done, total, true)
	if total > 0 {
		gbDone := float64(done) / (1024 * 1024 * 1024)
		gbTotal := float64(total) / (1024 * 1024 * 1024)
		SetLoadStage(fmt.Sprintf("reading %.1f of %.1f GB", gbDone, gbTotal))
		SetLoadProgress(float64(progress) * 100)
	} else {
		SetLoadProgress(float64(progress) * 100)
	}
	return 0
}

// BeginTrackedLoad marks a new load for progress reporting.
func BeginTrackedLoad(resolvedPath string, fileBytes int64) (stopMonitor func()) {
	loadCancel.Store(false)
	progressMu.Lock()
	progressActive = true
	progressPath = resolvedPath
	progressDone = 0
	progressTotal = fileBytes
	progressStarted = time.Now()
	progressUseCB = false
	progressSpeed = 0
	progressMu.Unlock()

	SetLoadBytes(0, fileBytes)
	if fileBytes > 0 {
		gb := float64(fileBytes) / (1024 * 1024 * 1024)
		SetLoadStage(fmt.Sprintf("reading 0.0 of %.1f GB", gb))
	}
	SetLoadETA(0)

	stop := make(chan struct{})
	go monitorRcharDuringLoad(stop, fileBytes)
	return func() { close(stop) }
}

// EndTrackedLoad clears loading status.
func EndTrackedLoad() {
	progressMu.Lock()
	progressActive = false
	progressPath = ""
	progressDone = 0
	progressTotal = 0
	progressUseCB = false
	progressSpeed = 0
	progressMu.Unlock()
	loadCancel.Store(false)
	ClearLoadBytes()
}

// RequestLoadCancel asks an in-flight load to stop.
func RequestLoadCancel() {
	loadCancel.Store(true)
}

// LoadCancelled reports whether a cancel was requested.
func LoadCancelled() bool {
	return loadCancel.Load()
}

// LoadingSnapshot returns the current load state for /engine/status.
func LoadingSnapshot() LoadingStatus {
	progressMu.Lock()
	defer progressMu.Unlock()
	if !progressActive {
		return LoadingStatus{}
	}
	s := LoadingStatus{
		Active:     true,
		Path:       DisplayModelPath(progressPath),
		BytesDone:  progressDone,
		BytesTotal: progressTotal,
		Started:    progressStarted.UTC().Format(time.RFC3339),
	}
	if progressSpeed > 0 && progressTotal > progressDone {
		s.ETAsec = float64(progressTotal-progressDone) / progressSpeed
	}
	return s
}

func progressCallbackEnabled() bool {
	s := strings.TrimSpace(os.Getenv("JANUS_LOAD_PROGRESS_CB"))
	if s == "" {
		return false
	}
	return strings.EqualFold(s, "1") || strings.EqualFold(s, "true") || strings.EqualFold(s, "yes")
}

// PatchModelParamsProgress wires llama_model_params.progress_callback when enabled.
func PatchModelParamsProgress(buf *[bridge.ModelParamsBufSize]byte, fileBytes int64) bool {
	if !progressCallbackEnabled() {
		return false
	}
	initProgressCallback()
	binary.LittleEndian.PutUint64(buf[modelProgressCBOffset:], uint64(progressCBPtr))
	binary.LittleEndian.PutUint64(buf[modelProgressDataOffset:], 0)
	progressMu.Lock()
	progressTotal = fileBytes
	progressMu.Unlock()
	return true
}

func recordProgressBytes(done, total int64, fromCallback bool) {
	progressMu.Lock()
	defer progressMu.Unlock()
	if !progressActive {
		return
	}
	if fromCallback && !progressUseCB {
		progressUseCB = true
		log.Printf("engine: load progress via llama progress_callback")
	}
	if done > progressDone {
		elapsed := time.Since(progressStarted).Seconds()
		if elapsed > 0.5 {
			progressSpeed = float64(done) / elapsed
		}
		progressDone = done
	}
	if total > 0 {
		progressTotal = total
	}
	SetLoadBytes(progressDone, progressTotal)
	if progressSpeed > 0 && progressTotal > progressDone {
		SetLoadETA(float64(progressTotal-progressDone) / progressSpeed)
	}
	pct := 0.0
	if progressTotal > 0 {
		pct = float64(progressDone) / float64(progressTotal) * 100
	}
	if pct > 100 {
		pct = 100
	}
	SetLoadProgress(pct)
}

func monitorRcharDuringLoad(stop <-chan struct{}, fileBytes int64) {
	startRchar, err := readProcRchar()
	if err != nil {
		log.Printf("engine: load progress: rchar unavailable: %v", err)
		return
	}
	tick := time.NewTicker(450 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			progressMu.Lock()
			useCB := progressUseCB
			progressMu.Unlock()
			if useCB {
				continue
			}
			rchar, err := readProcRchar()
			if err != nil {
				continue
			}
			done := rchar - startRchar
			if done < 0 {
				done = 0
			}
			if fileBytes > 0 && done > fileBytes*2 {
				// rchar counts more than file size (mmap, metadata); cap display at file size until callback takes over.
				done = fileBytes
			}
			recordProgressBytes(done, fileBytes, false)
			if fileBytes > 0 {
				gbDone := float64(done) / (1024 * 1024 * 1024)
				gbTotal := float64(fileBytes) / (1024 * 1024 * 1024)
				SetLoadStage(fmt.Sprintf("reading %.1f of %.1f GB", gbDone, gbTotal))
			}
		}
	}
}

func readProcRchar() (int64, error) {
	data, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "rchar:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return strconv.ParseInt(fields[1], 10, 64)
			}
		}
	}
	return 0, fmt.Errorf("rchar not found")
}
