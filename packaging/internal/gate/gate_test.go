package gate_test

import (
	"strings"
	"testing"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/gate"
)

func strPtr(s string) *string { return &s }

func TestIsNewer(t *testing.T) {
	cases := []struct {
		cask, requested string
		want            bool
	}{
		{"1.9.0", "1.10.0", true},
		{"1.10.0", "1.10.0", false},
		{"1.11.0", "1.10.0", false},
		{"", "1.0.0", true},
		{"latest", "1.0.0", true},
		{"1.0.0~beta.1", "1.0.0", true},
		{"1.0.0-1", "1.0.0", false},
	}
	for _, tc := range cases {
		if got := gate.IsNewer(tc.cask, tc.requested); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.cask, tc.requested, got, tc.want)
		}
	}
}

func TestPlanGate(t *testing.T) {
	cases := []struct {
		name            string
		cask, requested string
		artifact        *string
		release, force  bool
		action          gate.GateAction
		reasonContains  string
		reasonCode      string
	}{
		{"build behind", "1.0.0", "1.1.0", strPtr("1.1.0"), false, false, gate.ActionBuild, "building", ""},
		{"repair behind with release", "1.0.0", "1.1.0", strPtr("1.1.0"), true, false, gate.ActionRepairCask, "catching cask 1.0.0 up", ""},
		{"skip at requested", "1.1.0", "1.1.0", strPtr("1.1.0"), true, false, gate.ActionSkip, "already at requested", ""},
		{"skip at requested no release", "1.1.0", "1.1.0", strPtr("1.1.0"), false, false, gate.ActionSkip, "", ""},
		{"skip ahead", "1.2.0", "1.1.0", strPtr("1.1.0"), true, false, gate.ActionSkip, "ahead of requested", ""},
		{"not ready absent", "1.0.0", "1.1.0", nil, true, false, gate.ActionSkip, "not-ready: no published artifact for 1.1.0", "not-ready"},
		{"not ready mismatch", "1.0.0", "1.1.0", strPtr("1.0.0"), false, false, gate.ActionSkip, "resolved 1.0.0 does not match requested 1.1.0", "not-ready"},
		{"forced", "1.1.0", "1.1.0", strPtr("1.1.0"), true, true, gate.ActionBuild, "Forced smoke build", ""},
		{"forced not ready", "1.1.0", "1.1.0", nil, true, true, gate.ActionSkip, "not-ready", "not-ready"},
		{"empty cask", "", "1.1.0", strPtr("1.1.0"), false, false, gate.ActionBuild, "", ""},
		{"non-numeric cask", "latest", "1.1.0", strPtr("1.1.0"), false, false, gate.ActionBuild, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := gate.PlanGate(gate.GateInput{
				CaskVersion:      tc.cask,
				RequestedVersion: tc.requested,
				ArtifactVersion:  tc.artifact,
				ReleaseExists:    tc.release,
				Force:            tc.force,
			})
			if got.Action != tc.action {
				t.Errorf("action = %q, want %q", got.Action, tc.action)
			}
			if tc.reasonContains != "" && !strings.Contains(got.Reason, tc.reasonContains) {
				t.Errorf("reason = %q, want contains %q", got.Reason, tc.reasonContains)
			}
			if got.ReasonCode != tc.reasonCode {
				t.Errorf("reasonCode = %q, want %q", got.ReasonCode, tc.reasonCode)
			}
		})
	}
}
