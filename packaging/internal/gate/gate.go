package gate

import (
	"regexp"

	"github.com/edgarcnp/homebrew-tap/packaging/internal/debversion"
)

// GateAction is what the cask gate decided.
type GateAction string

const (
	ActionBuild      GateAction = "build"
	ActionSkip       GateAction = "skip"
	ActionRepairCask GateAction = "repair-cask"
)

// GateInput is the decision table's input.
type GateInput struct {
	CaskVersion      string
	RequestedVersion string
	ArtifactVersion  *string
	ReleaseExists    bool
	Force            bool
}

// GateDecision is the cask gate's verdict.
type GateDecision struct {
	Action     GateAction
	Reason     string
	ReasonCode string
}

var leadingDigit = regexp.MustCompile("^[0-9]")

// IsNewer reports whether the cask pin needs catching up to requested.
func IsNewer(caskVersion, requestedVersion string) bool {
	if caskVersion == "" || !leadingDigit.MatchString(caskVersion) {
		return true
	}
	if caskVersion == requestedVersion {
		return false
	}
	order, err := debversion.CompareDebVersions(caskVersion, requestedVersion)
	if err != nil {
		return true
	}
	return order <= 0
}

// PlanGate decides whether a run builds, skips, or only repairs the cask pin.
func PlanGate(input GateInput) GateDecision {
	caskVersion := input.CaskVersion
	requested := input.RequestedVersion

	if input.ArtifactVersion == nil {
		return GateDecision{
			Action:     ActionSkip,
			Reason:     "not-ready: no published artifact for " + requested,
			ReasonCode: "not-ready",
		}
	}
	if *input.ArtifactVersion != requested {
		return GateDecision{
			Action:     ActionSkip,
			Reason:     "not-ready: resolved " + *input.ArtifactVersion + " does not match requested " + requested,
			ReasonCode: "not-ready",
		}
	}
	if input.Force {
		return GateDecision{
			Action: ActionBuild,
			Reason: "Forced smoke build of requested " + requested + "; release and cask pin ignored",
		}
	}
	if IsNewer(caskVersion, requested) {
		if input.ReleaseExists {
			return GateDecision{
				Action: ActionRepairCask,
				Reason: "Release " + requested + " is already published; catching cask " + caskVersion + " up",
			}
		}
		return GateDecision{
			Action: ActionBuild,
			Reason: "Requested " + requested + " is newer than cask " + caskVersion + "; building",
		}
	}
	if caskVersion == requested {
		return GateDecision{
			Action: ActionSkip,
			Reason: "Cask " + caskVersion + " already at requested " + requested + "; skipping",
		}
	}
	return GateDecision{
		Action: ActionSkip,
		Reason: "Cask " + caskVersion + " is ahead of requested " + requested + "; skipping",
	}
}
