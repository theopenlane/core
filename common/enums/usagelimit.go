package enums

import "io"

// UsageLimitMetric is how usage is measured against a limit
type UsageLimitMetric string

var (
	// UsageLimitMetricCount counts each matching row or event as one
	UsageLimitMetricCount UsageLimitMetric = "COUNT"
	// UsageLimitMetricSum adds up a numeric field of each matching row or event
	UsageLimitMetricSum UsageLimitMetric = "SUM"
	// UsageLimitMetricInvalid is used when an unknown or unsupported value is provided
	UsageLimitMetricInvalid UsageLimitMetric = "USAGELIMITMETRIC_INVALID"
)

var usageLimitMetricValues = []UsageLimitMetric{
	UsageLimitMetricCount,
	UsageLimitMetricSum,
}

// Values returns a slice of strings representing all valid UsageLimitMetric values
func (UsageLimitMetric) Values() []string { return stringValues(usageLimitMetricValues) }

// String returns the string representation of the UsageLimitMetric value
func (r UsageLimitMetric) String() string { return string(r) }

// ToUsageLimitMetric converts a string to its corresponding UsageLimitMetric enum value
func ToUsageLimitMetric(r string) *UsageLimitMetric {
	return parse(r, usageLimitMetricValues, &UsageLimitMetricInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface
func (r UsageLimitMetric) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface
func (r *UsageLimitMetric) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }

// UsageLimitEnforcement is what happens when usage reaches a limit
type UsageLimitEnforcement string

var (
	// UsageLimitEnforcementBlock rejects the change that would go over the limit
	UsageLimitEnforcementBlock UsageLimitEnforcement = "BLOCK"
	// UsageLimitEnforcementWarn lets the change through and notifies organization administrators
	UsageLimitEnforcementWarn UsageLimitEnforcement = "WARN"
	// UsageLimitEnforcementInvalid is used when an unknown or unsupported value is provided
	UsageLimitEnforcementInvalid UsageLimitEnforcement = "USAGELIMITENFORCEMENT_INVALID"
)

var usageLimitEnforcementValues = []UsageLimitEnforcement{
	UsageLimitEnforcementBlock,
	UsageLimitEnforcementWarn,
}

// Values returns a slice of strings representing all valid UsageLimitEnforcement values
func (UsageLimitEnforcement) Values() []string { return stringValues(usageLimitEnforcementValues) }

// String returns the string representation of the UsageLimitEnforcement value
func (r UsageLimitEnforcement) String() string { return string(r) }

// ToUsageLimitEnforcement converts a string to its corresponding UsageLimitEnforcement enum value
func ToUsageLimitEnforcement(r string) *UsageLimitEnforcement {
	return parse(r, usageLimitEnforcementValues, &UsageLimitEnforcementInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface
func (r UsageLimitEnforcement) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface
func (r *UsageLimitEnforcement) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
