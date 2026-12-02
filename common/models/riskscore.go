package models

import (
	"io"
	"slices"

	"github.com/theopenlane/core/common/enums"
)

const (
	impactVeryLow  = 1.0
	impactLow      = 2.0
	impactMedium   = 3.0
	impactHigh     = 4.0
	impactCritical = 5.0

	likelihoodVeryLow  = 0.5
	likelihoodLow      = 1.0
	likelihoodMedium   = 2.0
	likelihoodHigh     = 3.0
	likelihoodVeryHigh = 4.0
)

var riskImpactWeights = map[enums.RiskImpact]float64{
	enums.RiskImpactLow:      impactLow,
	enums.RiskImpactModerate: impactMedium,
	enums.RiskImpactHigh:     impactHigh,
	enums.RiskImpactCritical: impactCritical,
}

var riskLikelihoodWeights = map[enums.RiskLikelihood]float64{
	enums.RiskLikelihoodVeryLow:  likelihoodVeryLow,
	enums.RiskLikelihoodLow:      likelihoodLow,
	enums.RiskLikelihoodMid:      likelihoodMedium,
	enums.RiskLikelihoodHigh:     likelihoodHigh,
	enums.RiskLikelihoodVeryHigh: likelihoodVeryHigh,
}

var vendorRiskImpactWeights = map[enums.VendorRiskImpact]float64{
	enums.VendorRiskImpactVeryLow:  impactVeryLow,
	enums.VendorRiskImpactLow:      impactLow,
	enums.VendorRiskImpactMedium:   impactMedium,
	enums.VendorRiskImpactHigh:     impactHigh,
	enums.VendorRiskImpactCritical: impactCritical,
}

var vendorRiskLikelihoodWeights = map[enums.VendorRiskLikelihood]float64{
	enums.VendorRiskLikelihoodVeryLow:  likelihoodVeryLow,
	enums.VendorRiskLikelihoodLow:      likelihoodLow,
	enums.VendorRiskLikelihoodMedium:   likelihoodMedium,
	enums.VendorRiskLikelihoodHigh:     likelihoodHigh,
	enums.VendorRiskLikelihoodVeryHigh: likelihoodVeryHigh,
}

// riskScoreBands maps the highest score in each band to its impact level, ordered by MaxScore ascending
var riskScoreBands = []RiskScoreBand{
	{Impact: enums.RiskImpactLow, MaxScore: DefaultRiskLowMaxScore},
	{Impact: enums.RiskImpactModerate, MaxScore: DefaultRiskMediumMaxScore},
	{Impact: enums.RiskImpactHigh, MaxScore: DefaultRiskHighMaxScore},
	{Impact: enums.RiskImpactCritical, MaxScore: DefaultRiskCriticalMaxScore},
}

// RiskScoreWeight is the numeric weight of one impact or likelihood value
type RiskScoreWeight struct {
	Value  string  `json:"value"`
	Weight float64 `json:"weight"`
}

// RiskScoreBand is the highest score that maps to an impact level
type RiskScoreBand struct {
	Impact   enums.RiskImpact `json:"impact"`
	MaxScore float64          `json:"maxScore"`
}

// RiskScoringMatrix holds the weights and bands used to score risks
type RiskScoringMatrix struct {
	Impacts     []RiskScoreWeight `json:"impacts"`
	Likelihoods []RiskScoreWeight `json:"likelihoods"`
	Bands       []RiskScoreBand   `json:"bands"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (r RiskScoringMatrix) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, r)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (r *RiskScoringMatrix) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, r)
}

// DefaultRiskScoringMatrix returns the risk weights in enum order and the score bands
func DefaultRiskScoringMatrix() RiskScoringMatrix {
	return RiskScoringMatrix{
		Impacts:     orderedWeights(enums.RiskImpact("").Values(), riskImpactWeights),
		Likelihoods: orderedWeights(enums.RiskLikelihood("").Values(), riskLikelihoodWeights),
		Bands:       slices.Clone(riskScoreBands),
	}
}

// orderedWeights returns the weight of each value in the given order
func orderedWeights[T ~string](values []string, weights map[T]float64) []RiskScoreWeight {
	out := make([]RiskScoreWeight, 0, len(values))
	for _, v := range values {
		out = append(out, RiskScoreWeight{Value: v, Weight: weights[T(v)]})
	}

	return out
}

// RiskImpactFromScore returns the impact level of the first band the score does not exceed, critical above all bands
func RiskImpactFromScore(score float64) enums.RiskImpact {
	for _, b := range riskScoreBands {
		if score <= b.MaxScore {
			return b.Impact
		}
	}

	return enums.RiskImpactCritical
}

// weightedScore returns impact weight * likelihood weight, 0 if either is unknown
func weightedScore[I, L comparable](impactWeights map[I]float64, likelihoodWeights map[L]float64, impact I, likelihood L) float64 {
	return impactWeights[impact] * likelihoodWeights[likelihood]
}

// RiskScore returns the risk score for an impact and likelihood, 0 if either is unknown
func RiskScore(impact enums.RiskImpact, likelihood enums.RiskLikelihood) float64 {
	return weightedScore(riskImpactWeights, riskLikelihoodWeights, impact, likelihood)
}

// VendorRiskScore returns the vendor risk score for an impact and likelihood, 0 if either is unknown
func VendorRiskScore(impact enums.VendorRiskImpact, likelihood enums.VendorRiskLikelihood) float64 {
	return weightedScore(vendorRiskImpactWeights, vendorRiskLikelihoodWeights, impact, likelihood)
}
