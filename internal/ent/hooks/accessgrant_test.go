package hooks

import (
	"slices"
	"testing"

	"github.com/samber/lo"
	"github.com/theopenlane/iam/fgax"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
)

// tupleStrings renders tuples for comparison
func tupleStrings(tuples []fgax.TupleKey) []string {
	return lo.Map(tuples, func(t fgax.TupleKey, _ int) string { return tupleIdentity(t) })
}

func TestAccessGrantTuples(t *testing.T) {
	docs := generated.AccessGrantEdges{AccessGrantDocuments: []*generated.AccessGrantDocument{{TrustCenterDocID: "doc1"}}}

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
			assert.Check(t, is.DeepEqual(tt.want, tupleStrings(accessGrantTuples(tt.grant))))
		})
	}
}

func TestTrustCenterDocGrantTuples(t *testing.T) {
	individually := "user:*|individually_grantable|trust_center_doc:doc1"
	full := "user:*|full_grant_included|trust_center_doc:doc1"

	tests := []struct {
		name        string
		visibility  enums.TrustCenterDocumentVisibility
		approval    enums.AccessGrantApprovalMethod
		wantWrites  []string
		wantDeletes []string
	}{
		{
			name:       "protected and approved automatically",
			visibility: enums.TrustCenterDocumentVisibilityProtected,
			approval:   enums.AccessGrantApprovalMethodAutomatic,
			wantWrites: []string{individually, full},
		},
		{
			name:        "protected and approved by a user",
			visibility:  enums.TrustCenterDocumentVisibilityProtected,
			approval:    enums.AccessGrantApprovalMethodManual,
			wantWrites:  []string{individually},
			wantDeletes: []string{full},
		},
		{
			name:        "not visible is not covered by grants",
			visibility:  enums.TrustCenterDocumentVisibilityNotVisible,
			approval:    enums.AccessGrantApprovalMethodAutomatic,
			wantDeletes: []string{individually, full},
		},
		{
			name:        "public needs no grant",
			visibility:  enums.TrustCenterDocumentVisibilityPubliclyVisible,
			approval:    enums.AccessGrantApprovalMethodAutomatic,
			wantDeletes: []string{individually, full},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writes, deletes := TrustCenterDocGrantTuples(&generated.TrustCenterDoc{ID: "doc1", Visibility: tt.visibility, ApprovalMethod: tt.approval})

			assert.Check(t, is.DeepEqual(slices.Sorted(slices.Values(tt.wantWrites)), slices.Sorted(slices.Values(tupleStrings(writes)))))
			assert.Check(t, is.DeepEqual(slices.Sorted(slices.Values(tt.wantDeletes)), slices.Sorted(slices.Values(tupleStrings(deletes)))))
		})
	}
}
