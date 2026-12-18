package hooks

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
)

// tupleStrings renders tuples for comparison
func tupleStrings(tuples []fgax.TupleKey) []string {
	return lo.Map(tuples, func(t fgax.TupleKey, _ int) string { return tupleIdentity(t) })
}

func TestAccessGrantTuples(t *testing.T) {
	docs := generated.AccessGrantEdges{TrustCenterDocs: []*generated.TrustCenterDoc{{ID: "doc1"}}}

	tests := []struct {
		name  string
		grant *generated.AccessGrant
		want  []string
	}{
		{
			name:  "active grant for all documents",
			grant: &generated.AccessGrant{ID: "g1", TrustCenterID: "tc1", Scope: enums.AccessGrantScopeAll, Status: enums.AccessGrantStatusActive},
			want: []string{
				"access_grant:g1|grant|trust_center:tc1",
				"access_grant:g1|all_documents_grant|trust_center:tc1",
				"user:anon_access_grant_g1|grantee|access_grant:g1",
			},
		},
		{
			name:  "active grant for selected documents",
			grant: &generated.AccessGrant{ID: "g1", TrustCenterID: "tc1", Scope: enums.AccessGrantScopeSelected, Status: enums.AccessGrantStatusActive, Edges: docs},
			want: []string{
				"access_grant:g1|grant|trust_center:tc1",
				"access_grant:g1|grant_parent|trust_center_doc:doc1",
				"user:anon_access_grant_g1|grantee|access_grant:g1",
			},
		},
		{
			name:  "pending grant has no grantee",
			grant: &generated.AccessGrant{ID: "g1", TrustCenterID: "tc1", Scope: enums.AccessGrantScopeAll, Status: enums.AccessGrantStatusPending},
			want: []string{
				"access_grant:g1|grant|trust_center:tc1",
				"access_grant:g1|all_documents_grant|trust_center:tc1",
			},
		},
		{
			name:  "revoked grant has no grantee",
			grant: &generated.AccessGrant{ID: "g1", TrustCenterID: "tc1", Scope: enums.AccessGrantScopeSelected, Status: enums.AccessGrantStatusRevoked, Edges: docs},
			want: []string{
				"access_grant:g1|grant|trust_center:tc1",
				"access_grant:g1|grant_parent|trust_center_doc:doc1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tupleStrings(accessGrantTuples(tt.grant)))
		})
	}
}

func TestTrustCenterDocGrantTuples(t *testing.T) {
	individually := "user:*|individually_grantable|trust_center_doc:doc1"
	full := "user:*|full_grant_included|trust_center_doc:doc1"

	tests := []struct {
		name        string
		visibility  enums.TrustCenterDocumentVisibility
		setting     enums.AccessSetting
		wantWrites  []string
		wantDeletes []string
	}{
		{
			name:       "protected in all grants",
			visibility: enums.TrustCenterDocumentVisibilityProtected,
			setting:    enums.AccessSettingAllGrants,
			wantWrites: []string{individually, full},
		},
		{
			name:        "protected individual only",
			visibility:  enums.TrustCenterDocumentVisibilityProtected,
			setting:     enums.AccessSettingIndividualOnly,
			wantWrites:  []string{individually},
			wantDeletes: []string{full},
		},
		{
			name:        "protected full only",
			visibility:  enums.TrustCenterDocumentVisibilityProtected,
			setting:     enums.AccessSettingFullOnly,
			wantWrites:  []string{full},
			wantDeletes: []string{individually},
		},
		{
			name:        "not visible is not covered by grants",
			visibility:  enums.TrustCenterDocumentVisibilityNotVisible,
			setting:     enums.AccessSettingAllGrants,
			wantDeletes: []string{individually, full},
		},
		{
			name:        "public needs no grant",
			visibility:  enums.TrustCenterDocumentVisibilityPubliclyVisible,
			setting:     enums.AccessSettingAllGrants,
			wantDeletes: []string{individually, full},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writes, deletes := TrustCenterDocGrantTuples(&generated.TrustCenterDoc{ID: "doc1", Visibility: tt.visibility, AccessSetting: tt.setting})

			assert.ElementsMatch(t, tt.wantWrites, tupleStrings(writes))
			assert.ElementsMatch(t, tt.wantDeletes, tupleStrings(deletes))
		})
	}
}
