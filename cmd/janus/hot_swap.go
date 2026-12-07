package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"janus/pkg/config"
	"janus/pkg/engine"
)

type loadParamConfigurer interface {
	SetLoadParams(ctxSize uint32, gpuLayers int)
}

type modelSwapOptions struct {
	CtxSize     uint32
	GpuLayers   *int
	Label       string
	ForceReload bool
}

func (r *router) hotSwapLocalModel(modelPath string, opts modelSwapOptions) (displayPath string, err error) {
	if r.provider == nil {
		return "", fmt.Errorf("no local engine — restart with INFERENCE_BACKEND=vulkan")
	}
	modelPath = strings.TrimSpace(modelPath)
	if modelPath == "" {
		return "", fmt.Errorf("model_path required")
	}

	resolved, err := engine.ResolveModelPath(modelPath)
	if err != nil {
		return "", err
	}
	displayPath = engine.DisplayModelPath(resolved)

	if os.Getenv("JANUS_PROOF_OOM") == "1" && strings.Contains(os.Getenv("JANUS_LISTEN_ADDR"), ":8995") {
		return displayPath, errors.New("janus/engine: GPU out of memory")
	}
	if err := canLoadModel(resolved); err != nil {
		return "", err
	}
	r.loadMu.Lock()
	defer r.loadMu.Unlock()
	return r.hotSwapLocalModelLocked(modelPath, opts, resolved, displayPath)
}

func (r *router) hotSwapLocalModelLocked(modelPath string, opts modelSwapOptions, resolved, displayPath string) (string, error) {
	var err error
	if !opts.ForceReload {
		if same, err := engine.SameModelFile(r.provider, resolved); err == nil && same {
			if opts.Label != "" {
				r.mu.Lock()
				r.defaultModel = opts.Label
				r.mu.Unlock()
			}
			return displayPath, nil
		}
	}

	if configurer, ok := r.provider.(loadParamConfigurer); ok {
		ctxSize := opts.CtxSize
		gpuL := -1
		useFixed := false
		if opts.GpuLayers != nil {
			gpuL = *opts.GpuLayers
			useFixed = true
		} else if prof, ok := config.ProfileForPath(resolved); ok && (prof.BlockCount > 0 || prof.CtxSize > 0 || prof.GpuLayers != 0) {
			gpuL = prof.GpuLayers
			if prof.CtxSize > 0 {
				ctxSize = prof.CtxSize
			}
		}
		if ctxSize == 0 {
			if prof, ok := config.ProfileForPath(resolved); ok && prof.CtxSize > 0 {
				ctxSize = prof.CtxSize
			}
		}
		if ctxSize == 0 {
			type gpuLayerReader interface {
				ActiveGPULayers() int
				ActiveCtxSize() uint32
			}
			if gl, ok := r.provider.(gpuLayerReader); ok {
				if gpuL < 0 {
					gpuL = gl.ActiveGPULayers()
				}
				if ctxSize == 0 {
					ctxSize = gl.ActiveCtxSize()
				}
			}
		}
		configurer.SetLoadParams(ctxSize, gpuL)
		if useFixed {
			if vb, ok := r.provider.(*engine.VulkanBackend); ok {
				vb.SetLoadParamsFixed(ctxSize, gpuL)
			}
		}
	}

	log.Printf("janus: hot-swapping model to %q", displayPath)
	if opts.ForceReload {
		if fl, ok := r.provider.(interface{ ForceLoadModel(string) error }); ok {
			err = fl.ForceLoadModel(modelPath)
		} else {
			err = r.provider.LoadModel(modelPath)
		}
	} else {
		err = r.provider.LoadModel(modelPath)
	}
	if err != nil {
		return displayPath, err
	}

	if amp, ok := r.provider.(interface {
		ActiveGPULayers() int
		ActiveCtxSize() uint32
		ActiveBlockCount() int
	}); ok {
		prof := config.ModelProfile{
			GpuLayers:  amp.ActiveGPULayers(),
			CtxSize:    amp.ActiveCtxSize(),
			BlockCount: amp.ActiveBlockCount(),
		}
		if old, ok := config.ProfileForPath(resolved); ok {
			prof.SpeedTPS = old.SpeedTPS
			prof.SpeedMeasuredAt = old.SpeedMeasuredAt
			prof.SpeedGPU = old.SpeedGPU
			prof.SpecSoloTPS = old.SpecSoloTPS
			prof.SpecDraftTPS = old.SpecDraftTPS
			prof.SpecDraftModel = old.SpecDraftModel
			prof.SpecMeasuredAt = old.SpecMeasuredAt
		}
		_ = config.SaveProfileForPath(resolved, prof)
	}

	label := displayPath
	if opts.Label != "" {
		label = opts.Label
	}
	r.mu.Lock()
	r.defaultModel = label
	r.mu.Unlock()

	log.Printf("janus: model loaded — %q", displayPath)
	return displayPath, nil
}
