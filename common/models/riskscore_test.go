package models

import (
	"fmt"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
)

func TestRiskScore(t *testing.T) {
	tests := []struct {
		impact     enums.RiskImpact
		likelihood enums.RiskLikelihood
		expected   float64
	}{
		{enums.RiskImpactCritical, enums.RiskLikelihoodVeryLow, 2.5},
		{enums.RiskImpactCritical, enums.RiskLikelihoodLow, 5},
		{enums.RiskImpactCritical, enums.RiskLikelihoodMid, 10},
		{enums.RiskImpactCritical, enums.RiskLikelihoodHigh, 15},
		{enums.RiskImpactCritical, enums.RiskLikelihoodVeryHigh, 20},
		{enums.RiskImpactHigh, enums.RiskLikelihoodVeryLow, 2},
		{enums.RiskImpactHigh, enums.RiskLikelihoodLow, 4},
		{enums.RiskImpactHigh, enums.RiskLikelihoodMid, 8},
		{enums.RiskImpactHigh, enums.RiskLikelihoodHigh, 12},
		{enums.RiskImpactHigh, enums.RiskLikelihoodVeryHigh, 16},
		{enums.RiskImpactModerate, enums.RiskLikelihoodVeryLow, 1.5},
		{enums.RiskImpactModerate, enums.RiskLikelihoodLow, 3},
		{enums.RiskImpactModerate, enums.RiskLikelihoodMid, 6},
		{enums.RiskImpactModerate, enums.RiskLikelihoodHigh, 9},
		{enums.RiskImpactModerate, enums.RiskLikelihoodVeryHigh, 12},
		{enums.RiskImpactLow, enums.RiskLikelihoodVeryLow, 1},
		{enums.RiskImpactLow, enums.RiskLikelihoodLow, 2},
		{enums.RiskImpactLow, enums.RiskLikelihoodMid, 4},
		{enums.RiskImpactLow, enums.RiskLikelihoodHigh, 6},
		{enums.RiskImpactLow, enums.RiskLikelihoodVeryHigh, 8},
		{enums.RiskImpactInvalid, enums.RiskLikelihoodMid, 0},
		{enums.RiskImpactHigh, enums.RiskLikelihoodInvalid, 0},
		{"", "", 0},
	}

	for _, tc := range tests {
		t.Run(tc.impact.String()+"_"+tc.likelihood.String(), func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expected, RiskScore(tc.impact, tc.likelihood)))
		})
	}
}

func TestVendorRiskScore(t *testing.T) {
	tests := []struct {
		impact     enums.VendorRiskImpact
		likelihood enums.VendorRiskLikelihood
		expected   float64
	}{
		{enums.VendorRiskImpactVeryLow, enums.VendorRiskLikelihoodVeryLow, 0.5},
		{enums.VendorRiskImpactLow, enums.VendorRiskLikelihoodLow, 2},
		{enums.VendorRiskImpactMedium, enums.VendorRiskLikelihoodMedium, 6},
		{enums.VendorRiskImpactHigh, enums.VendorRiskLikelihoodHigh, 12},
		{enums.VendorRiskImpactCritical, enums.VendorRiskLikelihoodVeryHigh, 20},
		{enums.VendorRiskImpactCritical, enums.VendorRiskLikelihoodVeryLow, 2.5},
		{enums.VendorRiskImpactInvalid, enums.VendorRiskLikelihoodHigh, 0},
		{enums.VendorRiskImpactHigh, enums.VendorRiskLikelihoodInvalid, 0},
	}

	for _, tc := range tests {
		t.Run(tc.impact.String()+"_"+tc.likelihood.String(), func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expected, VendorRiskScore(tc.impact, tc.likelihood)))
		})
	}
}

func TestRiskImpactFromScore(t *testing.T) {
	tests := []struct {
		score    float64
		expected enums.RiskImpact
	}{
		{-1, enums.RiskImpactLow},
		{0, enums.RiskImpactLow},
		{2.5, enums.RiskImpactLow},
		{5, enums.RiskImpactLow},
		{6, enums.RiskImpactModerate},
		{11, enums.RiskImpactModerate},
		{12, enums.RiskImpactHigh},
		{15, enums.RiskImpactHigh},
		{16, enums.RiskImpactCritical},
		{20, enums.RiskImpactCritical},
		{25, enums.RiskImpactCritical},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%v", tc.score), func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expected, RiskImpactFromScore(tc.score)))
		})
	}
}

func TestDefaultRiskScoringMatrix(t *testing.T) {
	matrix := DefaultRiskScoringMatrix()

	assert.Check(t, is.DeepEqual([]RiskScoreWeight{
		{Value: "LOW", Weight: 2},
		{Value: "MODERATE", Weight: 3},
		{Value: "HIGH", Weight: 4},
		{Value: "CRITICAL", Weight: 5},
	}, matrix.Impacts))

	assert.Check(t, is.DeepEqual([]RiskScoreWeight{
		{Value: "RARE", Weight: 0.5},
		{Value: "UNLIKELY", Weight: 1},
		{Value: "LIKELY", Weight: 2},
		{Value: "HIGHLY_LIKELY", Weight: 3},
		{Value: "ALMOST_CERTAIN", Weight: 4},
	}, matrix.Likelihoods))

	assert.Check(t, is.DeepEqual([]RiskScoreBand{
		{Impact: enums.RiskImpactLow, MaxScore: 5},
		{Impact: enums.RiskImpactModerate, MaxScore: 11},
		{Impact: enums.RiskImpactHigh, MaxScore: 15},
		{Impact: enums.RiskImpactCritical, MaxScore: 20},
	}, matrix.Bands))
}
