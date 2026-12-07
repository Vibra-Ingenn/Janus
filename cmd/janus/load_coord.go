package main

import (
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"janus/pkg/config"
	"janus/pkg/engine"
)

var (
	errAlreadyLoading = errors.New("already loading this model")
	errOtherLoading   = errors.New("wait, or press Stop loading")
)

type loadCoordinator struct {
	mu          sync.Mutex
	loading     bool
	path        string
	done        chan struct{}
	lastErr     error
	lastErrText string
	lastFix     *janusFix
}

func (lc *loadCoordinator) Loading() bool {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return lc.loading
}

func (lc *loadCoordinator) LoadingPath() string {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return lc.path
}

func (lc *loadCoordinator) Wait() error {
	lc.mu.Lock()
	d := lc.done
	lc.mu.Unlock()
	if d == nil {
		return nil
	}
	<-d
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return lc.lastErr
}

func (lc *loadCoordinator) startLoad(r *router, modelPath string, opts modelSwapOptions) error {
	resolved, err := engine.ResolveModelPath(modelPath)
	if err != nil {
		return err
	}

	lc.mu.Lock()
	if lc.loading {
		if strings.EqualFold(lc.path, resolved) {
			lc.mu.Unlock()
			return errAlreadyLoading
		}
		lc.mu.Unlock()
		return errOtherLoading
	}
	lc.loading = true
	lc.path = resolved
	lc.done = make(chan struct{})
	lc.lastErr = nil
	lc.lastErrText = ""
	lc.lastFix = nil
	lc.mu.Unlock()

	go func() {
		displayPath, loadErr := r.hotSwapLocalModel(modelPath, opts)
		if loadErr == nil {
			_ = os.Setenv("JANUS_MODEL_PATH", displayPath)
			gpuL := -1
			if opts.GpuLayers != nil {
				gpuL = *opts.GpuLayers
			}
			_ = config.SaveModelSettings(config.ModelSettings{
				ModelPath: displayPath,
				CtxSize:   opts.CtxSize,
				GpuLayers: gpuL,
				UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			})
			r.schedulePostLoadSpeed(resolved)
		} else if errors.Is(loadErr, engine.ErrLoadCancelled) {
			log.Printf("janus: model load cancelled for %q", engine.DisplayModelPath(resolved))
		} else if loadErr != nil {
			log.Printf("janus: model load failed for %q: %v", engine.DisplayModelPath(resolved), loadErr)
		}
		lc.mu.Lock()
		lc.lastErr = loadErr
		if loadErr != nil && !errors.Is(loadErr, engine.ErrLoadCancelled) {
			lc.lastErrText = loadErr.Error()
			lc.lastFix = janusFixForLocalLoad(loadErr)
		} else {
			lc.lastErrText = ""
			lc.lastFix = nil
		}
		lc.loading = false
		lc.path = ""
		close(lc.done)
		lc.done = nil
		lc.mu.Unlock()
	}()
	return nil
}

func (lc *loadCoordinator) LastLoadFailure() (string, *janusFix) {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if lc.loading || lc.lastErrText == "" {
		return "", nil
	}
	return lc.lastErrText, lc.lastFix
}
