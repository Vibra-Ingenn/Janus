package engine

// BeforeLoadModel, when set by cmd/janus, runs trusted-template and other guards before each GGUF load.
var BeforeLoadModel func(path string, p Provider) error

// TrustedTemplateForLoad, when set by cmd/janus, re-resolves the trusted template immediately before
// apply (inside tryLoadLocked) so the decision cannot be lost between the pre-unload hook and load.
var TrustedTemplateForLoad func(path string) (tmpl, status, note string, ok bool)