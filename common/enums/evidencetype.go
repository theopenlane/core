package enums

import "io"

// EvidenceType is a custom type representing the kinds of evidence.
type EvidenceType string

var (
	// EvidenceTypeLog indicates a log
	EvidenceTypeLog EvidenceType = "LOG"
	// EvidenceTypeReport indicates a report
	EvidenceTypeReport EvidenceType = "REPORT"
	// EvidenceTypeScreenshot indicates a screenshot
	EvidenceTypeScreenshot EvidenceType = "SCREENSHOT"
	// EvidenceTypeConfiguration indicates a configuration
	EvidenceTypeConfiguration EvidenceType = "CONFIGURATION"
	// EvidenceTypePolicy indicates a policy
	EvidenceTypePolicy EvidenceType = "POLICY"
	// EvidenceTypeProcedure indicates a procedure
	EvidenceTypeProcedure EvidenceType = "PROCEDURE"
	// EvidenceTypeAuditRecord indicates an audit record
	EvidenceTypeAuditRecord EvidenceType = "AUDIT_RECORD"
	// EvidenceTypeInvalid is used when an unknown or unsupported value is provided.
	EvidenceTypeInvalid EvidenceType = "EVIDENCETYPE_INVALID"
)

var evidenceTypeValues = []EvidenceType{EvidenceTypeLog, EvidenceTypeReport, EvidenceTypeScreenshot, EvidenceTypeConfiguration, EvidenceTypePolicy, EvidenceTypeProcedure, EvidenceTypeAuditRecord}

// Values returns a slice of strings representing all valid EvidenceType values.
func (EvidenceType) Values() []string { return stringValues(evidenceTypeValues) }

// String returns the string representation of the EvidenceType value.
func (r EvidenceType) String() string { return string(r) }

// ToEvidenceType converts a string to its corresponding EvidenceType enum value.
func ToEvidenceType(r string) *EvidenceType {
	return parse(r, evidenceTypeValues, &EvidenceTypeInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r EvidenceType) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *EvidenceType) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
