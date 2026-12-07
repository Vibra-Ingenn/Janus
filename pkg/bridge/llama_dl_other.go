//go:build !linux

package bridge

// platformFixups does nothing outside Linux. On Windows x64 a settings block
// passed "by value" is really passed as a pointer to a copy, which is exactly
// what LoadModelFromFile, NewContextWithModel and Decode already do.
func (lib *LlamaLib) platformFixups() error { return nil }
