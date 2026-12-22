package build

import "testing"

func TestOptionsMetadataSidecarDefault(t *testing.T) {
	options := OptionsFromEnv(func(string) string { return "" })
	if options.metadataSidecar() != "1" {
		t.Errorf("sidecar default = %q", options.metadataSidecar())
	}
}
