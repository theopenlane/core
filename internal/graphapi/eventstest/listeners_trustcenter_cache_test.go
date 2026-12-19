//go:build test

package eventstest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/entx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
)

func TestTrustCenterCacheListeners(t *testing.T) {
	var refreshHits atomic.Int64

	refreshServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fresh") == "1" {
			refreshHits.Add(1)
		}

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(refreshServer.Close)

	// the http scheme puts trustcenterurl.BuildURL in test mode, routing every refresh to the
	// local server so refreshes succeed instead of retrying against unresolvable hosts
	hooks.SetTrustCenterConfig(hooks.TrustCenterConfig{
		CnameTarget:              th.CnameTargetTest,
		PreviewZoneID:            th.MappableDomainZoneTestID,
		DefaultTrustCenterDomain: strings.TrimPrefix(refreshServer.URL, "http://"),
		CacheRefreshScheme:       "http",
	})
	t.Cleanup(func() {
		hooks.SetTrustCenterConfig(hooks.TrustCenterConfig{
			CnameTarget:              th.CnameTargetTest,
			PreviewZoneID:            th.MappableDomainZoneTestID,
			DefaultTrustCenterDomain: th.DefaultDomainTest,
		})
	})

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	// the runtime is created after seeding so only the mutations under test dispatch
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.TrustCenterCacheListeners())
	assert.NilError(t, err)
	t.Cleanup(setup.Teardown)

	refreshDelta := func(t *testing.T, mutate func()) int64 {
		t.Helper()

		before := refreshHits.Load()
		mutate()
		waitForGala(t, setup.Runtime)

		return refreshHits.Load() - before
	}

	var privateDoc, publicDoc *generated.TrustCenterDoc

	t.Run("not visible doc create skips refresh", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			privateDoc = (&th.TrustCenterDocBuilder{
				Client:        suite.Client,
				TrustCenterID: trustCenter.ID,
				Visibility:    enums.TrustCenterDocumentVisibilityNotVisible,
			}).MustNew(tcOrg.Owner.UserCtx, t)
		})

		assert.Check(t, is.Equal(enums.TrustCenterDocumentVisibilityNotVisible, privateDoc.Visibility))
		assert.Check(t, is.Equal(int64(0), delta))
	})

	t.Run("doc update without visibility change skips refresh", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			err := suite.Client.DB.TrustCenterDoc.UpdateOneID(privateDoc.ID).
				SetTitle("Cache Listener Private Doc Renamed").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))
	})

	t.Run("publicly visible doc create refreshes", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			publicDoc = (&th.TrustCenterDocBuilder{
				Client:        suite.Client,
				TrustCenterID: trustCenter.ID,
				Visibility:    enums.TrustCenterDocumentVisibilityPubliclyVisible,
			}).MustNew(tcOrg.Owner.UserCtx, t)
		})

		assert.Check(t, is.Equal(int64(1), delta))
	})

	t.Run("doc visibility change refreshes", func(t *testing.T) {
		// the API path pre-caches the mutation's old row, which the post-mutation
		// visibility-tuple hook requires; a bare ent update trips ent's old-value guard
		delta := refreshDelta(t, func() {
			_, err := suite.Client.API.UpdateTrustCenterDoc(tcOrg.Owner.UserCtx, publicDoc.ID, testclient.UpdateTrustCenterDocInput{
				Visibility: &enums.TrustCenterDocumentVisibilityProtected,
			}, nil, nil)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))
	})

	t.Run("soft deleted doc refreshes", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			err := suite.Client.DB.TrustCenterDoc.DeleteOneID(privateDoc.ID).Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))
	})

	t.Run("note create linked to trust center refreshes", func(t *testing.T) {
		var note *generated.Note

		delta := refreshDelta(t, func() {
			note = (&th.NoteBuilder{
				Client:        suite.Client,
				TrustCenterID: trustCenter.ID,
			}).MustNew(tcOrg.Owner.UserCtx, t)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Note.UpdateOneID(note.ID).
				SetText("cache listener note update without linkage change").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))
	})

	t.Run("trust center entity create refreshes", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			(&th.TrustCenterEntityBuilder{
				Client:        suite.Client,
				TrustCenterID: trustCenter.ID,
			}).MustNew(tcOrg.Owner.UserCtx, t)
		})

		assert.Check(t, is.Equal(int64(1), delta))
	})

	t.Run("subprocessor mutations refresh linked trust centers", func(t *testing.T) {
		var sub *generated.Subprocessor

		delta := refreshDelta(t, func() {
			sub = (&th.SubprocessorBuilder{Client: suite.Client}).MustNew(tcOrg.Owner.UserCtx, t)
		})

		assert.Check(t, is.Equal(int64(0), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.TrustCenterSubprocessor.Create().
				SetTrustCenterID(trustCenter.ID).
				SetSubprocessorID(sub.ID).
				SetCountries([]string{"US"}).
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Subprocessor.UpdateOneID(sub.ID).
				SetName("cache-listener-renamed-vendor").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Subprocessor.UpdateOneID(sub.ID).
				SetDescription("cache listener vendor description").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Subprocessor.UpdateOneID(sub.ID).
				SetTags([]string{"cache-listener"}).
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))
	})

	t.Run("trust center control mutations refresh the owning trust center", func(t *testing.T) {
		var tcControl, regularControl *generated.Control

		delta := refreshDelta(t, func() {
			var err error

			tcControl, err = suite.Client.DB.Control.Create().
				SetRefCode("CACHE-TC-1").
				SetTitle("Cache Listener Trust Center Control").
				SetOwnerID(tcOrg.OrganizationID).
				SetIsTrustCenterControl(true).
				SetTrustCenterVisibility(enums.TrustCenterControlVisibilityNotVisible).
				Save(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))

		delta = refreshDelta(t, func() {
			var err error

			regularControl, err = suite.Client.DB.Control.Create().
				SetRefCode("CACHE-REGULAR-1").
				SetOwnerID(tcOrg.OrganizationID).
				Save(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))

		delta = refreshDelta(t, func() {
			_, err := suite.Client.API.UpdateControl(tcOrg.Owner.UserCtx, tcControl.ID, testclient.UpdateControlInput{
				TrustCenterVisibility: &enums.TrustCenterControlVisibilityPubliclyVisible,
			})
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Control.UpdateOneID(tcControl.ID).
				SetTitle("Cache Listener Trust Center Control Renamed").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Control.UpdateOneID(tcControl.ID).
				SetTags([]string{"cache-listener"}).
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Control.UpdateOneID(regularControl.ID).
				SetTitle("Cache Listener Regular Control Renamed").
				Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))

		delta = refreshDelta(t, func() {
			err := suite.Client.DB.Control.DeleteOneID(tcControl.ID).Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(1), delta))
	})

	t.Run("soft deleted trust center refreshes via skip soft delete load", func(t *testing.T) {
		// cascaded child soft deletes emit their own events and each resolves back to the
		// still-loadable trust center, so the delta is at least one
		delta := refreshDelta(t, func() {
			err := suite.Client.DB.TrustCenter.DeleteOneID(trustCenter.ID).Exec(dbCtx)
			assert.NilError(t, err)
		})

		assert.Check(t, delta >= 1, "expected at least one refresh, got %d", delta)
	})

	t.Run("hard deleted trust center acks without refresh", func(t *testing.T) {
		delta := refreshDelta(t, func() {
			err := suite.Client.DB.TrustCenter.DeleteOneID(trustCenter.ID).Exec(entx.SkipSoftDelete(dbCtx))
			assert.NilError(t, err)
		})

		assert.Check(t, is.Equal(int64(0), delta))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
