package models

import (
	"io"

	"github.com/theopenlane/core/common/enums"
)

// ControlClassRequirement is how a control applies to one class
type ControlClassRequirement struct {
	// Class is the identifier of the class
	Class string `json:"class"`
	// Applicable indicates if the control applies to the class at all
	Applicable bool `json:"applicable"`
	// RequirementLevel is the effective RFC 2119 keyword
	RequirementLevel enums.RequirementLevel `json:"requirementLevel,omitempty"`
	// Statement is the class statement
	Statement string `json:"statement,omitempty"`
	// FollowingInformation is the enumerated items
	FollowingInformation []string `json:"followingInformation,omitempty"`
	// Timeframes are the deadlines set
	Timeframes []RequirementTimeframe `json:"timeframes,omitempty"`
	// EvidenceRequests are the artifacts expected
	EvidenceRequests []EvidenceRequests `json:"evidenceRequests,omitempty"`
	// Guidance is the class notes
	Guidance []string `json:"guidance,omitempty"`
}

// ControlRequirementDetails are the structured parts of a requirement
type ControlRequirementDetails struct {
	// FollowingInformation is the enumerated items
	FollowingInformation []string `json:"followingInformation,omitempty"`
	// Timeframes are the deadlines the requirement sets
	Timeframes []RequirementTimeframe `json:"timeframes,omitempty"`
	// Notifications are the parties to notify
	Notifications []RequirementNotification `json:"notifications,omitempty"`
	// CorrectiveActions are the consequences of not meeting it
	CorrectiveActions []string `json:"correctiveActions,omitempty"`
	// Warning is a caution
	Warning string `json:"warning,omitempty"`
	// Examples are worked examples
	Examples []RequirementExample `json:"examples,omitempty"`
	// Related are the ref codes of other controls
	Related []string `json:"related,omitempty"`
	// ArtifactSchema is the published schema
	ArtifactSchema *Reference `json:"artifactSchema,omitempty"`
	// Terms are the standard defined terms the requirement uses
	Terms []string `json:"terms,omitempty"`
}

// RequirementTimeframe is a deadline a requirement sets
type RequirementTimeframe struct {
	// Unit is the unit the timeframe is measured in
	Unit string `json:"unit"`
	// Value is the number of units
	Value float64 `json:"value,omitempty"`
	// Min is the lower bound
	Min float64 `json:"min,omitempty"`
	// Max is the upper bound
	Max float64 `json:"max,omitempty"`
	// Level is the severity or impact level
	Level string `json:"level,omitempty"`
	// Key is the standard's identifier of the deliverable
	Key string `json:"key,omitempty"`
	// Description is what the timeframe governs
	Description string `json:"description,omitempty"`
}

// RequirementNotification is a party a requirement says must be notified
type RequirementNotification struct {
	// Party is who must be notified
	Party string `json:"party,omitempty"`
	// Method is the channel used for the notification
	Method string `json:"method,omitempty"`
	// Target is the address or location the notification is sent to
	Target string `json:"target,omitempty"`
	// Name is the name of the notification target
	Name string `json:"name,omitempty"`
	// Note is a clarification about the notification
	Note string `json:"note,omitempty"`
	// Optional indicates the notification is not required
	Optional bool `json:"optional,omitempty"`
}

// RequirementExample is a worked example
type RequirementExample struct {
	// Title is the heading of the example
	Title string `json:"title,omitempty"`
	// KeyTests are the checks the example illustrates
	KeyTests []string `json:"keyTests,omitempty"`
	// Examples are the example statements
	Examples []string `json:"examples,omitempty"`
}

// StandardDefinition is a term defined by a standard
type StandardDefinition struct {
	// ID is the unique identifier for the definition within the standard
	ID string `json:"id"`
	// Term is the term being defined
	Term string `json:"term"`
	// Definition is the meaning
	Definition string `json:"definition"`
	// Category is the grouping
	Category string `json:"category,omitempty"`
	// AlternateTerms are other spellings or forms of the term
	AlternateTerms []string `json:"alternateTerms,omitempty"`
	// Notes are clarifications
	Notes []string `json:"notes,omitempty"`
	// References are the external sources the definition is drawn from
	References []Reference `json:"references,omitempty"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (c ControlClassRequirement) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, c)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (c *ControlClassRequirement) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, c)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (c ControlRequirementDetails) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, c)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (c *ControlRequirementDetails) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, c)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (s StandardDefinition) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, s)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (s *StandardDefinition) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, s)
}
