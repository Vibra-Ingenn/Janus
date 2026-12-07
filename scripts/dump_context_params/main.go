// One-off: print llama_context_default_params bytes from the bundled b12098 lib.
// go run ./scripts/dump_context_params (from janus/, with cwd lib/linux)
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"unsafe"

	"janus/pkg/bridge"
)

func main() {
	libDir := filepath.Join("lib", "linux")
	_ = os.Chdir(libDir)
	lib, err := bridge.Open("libllama.so")
	if err != nil {
		log.Fatal(err)
	}
	defer lib.Close()
	p := lib.ContextDefaultParams(8192, 8)
	buf := (*[bridge.LlamaContextParamsSize]byte)(unsafe.Pointer(&p))[:]
	fmt.Printf("struct size mirror=%d\n", bridge.LlamaContextParamsSize)
	for i := 0; i < len(buf) && i < 168; i += 4 {
		v := uint32(buf[i]) | uint32(buf[i+1])<<8 | uint32(buf[i+2])<<16 | uint32(buf[i+3])<<24
		fmt.Printf("  off %2d: %10d (0x%08x)\n", i, int32(v), v)
	}
}
