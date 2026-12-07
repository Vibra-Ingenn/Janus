//go:build linux

package bridge

import (
	"fmt"
	"unsafe"
)

// On Linux (System V x86-64 calling convention) a C struct passed by value is
// copied into the call itself. On Windows x64 it is passed as a pointer to a copy.
// The shared bridge passes a pointer (the Windows way), so on Linux the engine
// read garbage ("n_batch and n_ubatch cannot both be zero").
//
// This file binds the three by-value calls with Go structs of the exact C size
// and swaps them in behind the existing pointer-taking functions, so every
// caller stays the same on both systems. Pure Go: purego (v0.11+) copies the struct.
//
// Sizes are llama.cpp b13024 (lib/linux/ENGINE_PIN.txt), measured on Linux with
// objdump on llama_context_default_params / llama_init_from_model and llama.h:
// model params 80, context params 176, batch 56.
// If the engine is upgraded, re-measure and update these numbers.

const (
	linuxModelParamsSize   = 80
	linuxContextParamsSize = 176
	linuxBatchSize         = 56
)

// Opaque byte-exact copies. Large structs are passed in memory on System V,
// so only the size matters, not the field types.
type modelParamsByValue struct{ W [linuxModelParamsSize / 8]uint64 }
type contextParamsByValue struct{ W [linuxContextParamsSize / 8]uint64 }
type batchByValue struct{ W [linuxBatchSize / 8]uint64 }

func (lib *LlamaLib) platformFixups() error {
	var (
		loadModel   func(path string, p modelParamsByValue) uintptr
		initContext func(model uintptr, p contextParamsByValue) uintptr
		decode      func(ctx uintptr, b batchByValue) int32
	)
	if err := registerSymFirst(&loadModel, lib.handle, "llama_model_load_from_file", "llama_load_model_from_file"); err != nil {
		return fmt.Errorf("bridge: linux by-value load model: %w", err)
	}
	if err := registerSymFirst(&initContext, lib.handle, "llama_init_from_model", "llama_new_context_with_model"); err != nil {
		return fmt.Errorf("bridge: linux by-value init context: %w", err)
	}
	if err := registerSym(&decode, lib.handle, "llama_decode"); err != nil {
		return fmt.Errorf("bridge: linux by-value bind decode: %w", err)
	}

	lib.LoadModelFromFile = func(path string, paramsPtr uintptr) uintptr {
		return loadModel(path, *(*modelParamsByValue)(unsafe.Pointer(paramsPtr)))
	}
	lib.NewContextWithModel = func(model uintptr, paramsPtr uintptr) uintptr {
		return initContext(model, *(*contextParamsByValue)(unsafe.Pointer(paramsPtr)))
	}
	lib.Decode = func(ctx uintptr, batchPtr uintptr) int32 {
		return decode(ctx, *(*batchByValue)(unsafe.Pointer(batchPtr)))
	}
	return nil
}