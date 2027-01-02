package models

import (
	"io"

	"github.com/theopenlane/core/common/enums"
)

// ChangeNotice describes a change to the service announced in a trust center post
type ChangeNotice struct {
	// ChangeType is the kind of change
	ChangeType enums.ChangeType `json:"changeType,omitempty"`
	// ChangeTypeExplanation is why the change is of that kind
	ChangeTypeExplanation string `json:"changeTypeExplanation,omitempty"`
	// Reason is why the change is being made
	Reason string `json:"reason,omitempty"`
	// CustomerImpact is how the change affects customers
	CustomerImpact string `json:"customerImpact,omitempty"`
	// ImpactAnalysis is the analysis of the security impact of the change
	ImpactAnalysis string `json:"impactAnalysis,omitempty"`
	// RelatedVulnerability is the vulnerability the change relates to
	RelatedVulnerability string `json:"relatedVulnerability,omitempty"`
	// Plan is how and when the change is carried out
	Plan *ChangePlan `json:"plan,omitempty"`
	// ImpactedControls are the ref codes of the controls the change affects
	ImpactedControls []string `json:"impactedControls,omitempty"`
}

// ChangePlan is how and when a change is carried out
type ChangePlan struct {
	// Summary is an overview of the plan
	Summary string `json:"summary,omitempty"`
	// PlannedStart is when the change is planned to start
	PlannedStart *DateTime `json:"plannedStart,omitempty"`
	// PlannedCompletion is when the change is planned to be complete
	PlannedCompletion *DateTime `json:"plannedCompletion,omitempty"`
	// Milestones are the steps of the plan
	Milestones []ChangeMilestone `json:"milestones,omitempty"`
}

// ChangeMilestone is a step of a change plan
type ChangeMilestone struct {
	// Description is what the milestone accomplishes
	Description string `json:"description,omitempty"`
	// TargetDate is when the milestone is planned to be reached
	TargetDate *DateTime `json:"targetDate,omitempty"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (c ChangeNotice) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, c)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (c *ChangeNotice) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, c)
}
