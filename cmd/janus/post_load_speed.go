package main

import (
	"context"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"janus/pkg/config"
	"janus/pkg/engine"
)

var speedMeasureBusy int32

func (r *router) schedulePostLoadSpeed(resolvedPath string) {
	if !measureSpeedAfterLoadEnabled() || r.provider == nil {
		return
	}
	go r.runPostLoadSpeed(resolvedPath)
}

func (r *router) runPostLoadSpeed(resolvedPath string) {
	if !atomic.CompareAndSwapInt32(&speedMeasureBusy, 0, 1) {
		return
	}
	defer atomic.StoreInt32(&speedMeasureBusy, 0)

	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	type genProvider interface {
		PredictWithLimit(ctx context.Context, prompt string, maxNewTokens int) (string, error)
	}
	gp, ok := r.provider.(genProvider)
	if !ok {
		return
	}

	r.loadMu.Lock()
	defer r.loadMu.Unlock()
	same, err := engine.SameModelFile(r.provider, resolvedPath)
	if err != nil || !same {
		return
	}

	start := time.Now()
	_, err = gp.PredictWithLimit(ctx, "Count from 1 to 40.", 64)
	if err != nil {
		log.Printf("janus: post-load speed test failed: %v", err)
		return
	}
	elapsed := time.Since(start).Seconds()
	if elapsed <= 0 {
		return
	}
	tps := float64(64) / elapsed
	gpu := strings.TrimSpace(os.Getenv("JANUS_GPU_NAME"))
	if gpu == "" {
		gpu = "this PC"
	}
	if err := config.TouchProfileSpeed(resolvedPath, tps, gpu); err != nil {
		log.Printf("janus: save speed profile: %v", err)
	}
	log.Printf("janus: measured about %.1f tokens/s after load for %s", tps, engine.DisplayModelPath(resolvedPath))
}
