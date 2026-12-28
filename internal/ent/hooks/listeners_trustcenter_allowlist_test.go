package hooks

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmodule"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgsubscription"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/utils/jsonx"
)

func TestTrustCenterAllowlistListenersAccept(t *testing.T) {
	listeners := map[string]entityops.MutationListener{}

	for _, registration := range TrustCenterAllowlistListeners() {
		listener, ok := registration.(entityops.MutationListener)
		if !ok {
			continue
		}

		assert.NilError(t, listener.Validate())

		listeners[listener.Schema.Name] = listener
	}

	changed := func(operation string, fields ...string) entityops.MutationPayload {
		return entityops.MutationPayload{Operation: operation, ChangeSet: entityops.ChangeSet{ChangedFields: fields}}
	}

	tests := []struct {
		name    string
		schema  *entityops.Schema
		payload entityops.MutationPayload
		want    bool
	}{
		{name: "trust center create", schema: entityops.SchemaTrustCenter, payload: changed(entityops.OpCreate), want: true},
		{name: "trust center soft delete", schema: entityops.SchemaTrustCenter, payload: changed(entityops.OpSoftDelete), want: true},
		{name: "trust center slug update", schema: entityops.SchemaTrustCenter, payload: changed(entityops.OpUpdateOne, trustcenter.FieldSlug), want: true},
		{name: "trust center preview domain update", schema: entityops.SchemaTrustCenter, payload: changed(entityops.OpUpdateOne, trustcenter.FieldPreviewDomainID), want: true},
		{name: "trust center unrelated update", schema: entityops.SchemaTrustCenter, payload: changed(entityops.OpUpdateOne, trustcenter.FieldPreviewStatus), want: false},
		{name: "module restore", schema: entityops.SchemaOrgModule, payload: changed(entityops.OpUpdateOne, orgmodule.FieldDeletedAt), want: true},
		{name: "module price update", schema: entityops.SchemaOrgModule, payload: changed(entityops.OpUpdateOne, orgmodule.FieldPriceID), want: false},
		{name: "subscription active update", schema: entityops.SchemaOrgSubscription, payload: changed(entityops.OpUpdate, orgsubscription.FieldActive), want: true},
		{name: "subscription status update", schema: entityops.SchemaOrgSubscription, payload: changed(entityops.OpUpdateOne, orgsubscription.FieldStripeSubscriptionStatus), want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Check(t, is.Equal(tc.want, listeners[tc.schema.Name].Accepts(tc.payload)))
		})
	}
}

func TestTrustCenterAllowlistEncodesEmptyLists(t *testing.T) {
	content, err := jsonx.ToRawMessage(trustCenterAllowlist{Slugs: []string{}, Hosts: []string{}})
	assert.NilError(t, err)
	assert.Check(t, is.Equal(`{"slugs":[],"hosts":[]}`, string(content)))
}
