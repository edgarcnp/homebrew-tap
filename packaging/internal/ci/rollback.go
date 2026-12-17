package ci

import "fmt"

// PublishRollbackPlan is the decision for removing a half-published release.
type PublishRollbackPlan struct {
	Action  string
	Tag     string
	Message string
}

// PlanPublishRollback decides what to remove after a publish failure. Only a
// release created by this run may be touched.
func PlanPublishRollback(tag string, releaseCreated, releaseExists, tagExists bool) PublishRollbackPlan {
	if !releaseCreated {
		return PublishRollbackPlan{
			Action:  "none",
			Tag:     tag,
			Message: fmt.Sprintf("this run did not create release %s; leaving any existing release and tag alone", tag),
		}
	}
	if releaseExists {
		return PublishRollbackPlan{
			Action:  "delete-release",
			Tag:     tag,
			Message: fmt.Sprintf("removing partial release %s", tag),
		}
	}
	if tagExists {
		return PublishRollbackPlan{
			Action:  "delete-tag",
			Tag:     tag,
			Message: fmt.Sprintf("removing tag %s, which has no release", tag),
		}
	}
	return PublishRollbackPlan{
		Action:  "none",
		Tag:     tag,
		Message: fmt.Sprintf("release %s is already gone and no tag remains", tag),
	}
}
