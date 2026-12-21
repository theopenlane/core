package hooks_test

import (
	"context"
	"slices"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/brianvoe/gofakeit/v7"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/utils/ulids"
	"github.com/vektah/gqlparser/v2/ast"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	enttx "github.com/theopenlane/core/v2/internal/ent/tx"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

// ndaTemplateFileHash is the md5 hash recorded on the seeded nda template file
const ndaTemplateFileHash = "0cc175b9c0f1b6a831c399e269772661"

// hookTestCapabilities let a test caller reach the hooks without the policies or the modules of its organization
const hookTestCapabilities = auth.CapInternalOperation | auth.CapBypassFeatureCheck

// accessGrantFixture is a trust center with an nda template and documents of every kind a grant can and cannot name
type accessGrantFixture struct {
	// ctx is the owner of the trust center running as an internal operation
	ctx context.Context
	// userID is the owner the context runs as
	userID string
	// orgID is the organization that owns the trust center
	orgID string
	// trustCenterID is the trust center the documents belong to
	trustCenterID string
	// templateID is the nda template of the trust center
	templateID string
	// templateFileID is the file attached to the nda template
	templateFileID string
	// autoDocID is a protected document included in grants for all documents
	autoDocID string
	// manualDocID is a protected document a user must approve
	manualDocID string
	// publicDocID is a document a grant cannot name
	publicDocID string
}

// seedAccessGrantFixture creates an organization with a trust center, its nda template and its documents
func (s *HookTestSuite) seedAccessGrantFixture() accessGrantFixture {
	t := s.T()

	owner := s.seedUser()
	assert.Assert(t, len(owner.Edges.OrgMemberships) > 0)

	orgID := owner.Edges.OrgMemberships[0].OrganizationID

	// the hooks are under test, not the policies or the modules of the organization
	ctx := auth.NewTestContextWithOrgID(owner.ID, orgID, auth.WithOrganizationRole(auth.OwnerRole))
	ctx = auth.WithCallerCapabilities(generated.NewContext(ctx, s.client), hookTestCapabilities)

	trustCenter, err := s.client.TrustCenter.Create().SetOwnerID(orgID).Save(ctx)
	assert.NilError(t, err)

	// system admins see every trust center, one left behind blocks the tests that create theirs as one
	t.Cleanup(func() {
		assert.Check(t, s.client.TrustCenter.DeleteOneID(trustCenter.ID).Exec(ctx))
	})

	// files are checked against the modules of the organization unless the caller holds every system capability
	fileCtx := auth.WithCallerCapabilities(ctx, auth.CapBypassOrgFilter|auth.CapSystemSweep)

	newFile := func() *generated.File {
		file, err := s.client.File.Create().
			SetProvidedFileName(gofakeit.Word() + ".pdf").
			SetProvidedFileExtension("pdf").
			SetDetectedContentType("application/pdf").
			SetURI(gofakeit.URL()).
			SetMd5Hash(ndaTemplateFileHash).
			Save(fileCtx)
		assert.NilError(t, err)

		return file
	}

	newDoc := func(visibility enums.TrustCenterDocumentVisibility, method enums.AccessGrantApprovalMethod) string {
		doc, err := s.client.TrustCenterDoc.Create().
			SetTitle(gofakeit.Sentence()).
			SetTrustCenterID(trustCenter.ID).
			SetOriginalFileID(newFile().ID).
			SetVisibility(visibility).
			SetApprovalMethod(method).
			Save(ctx)
		assert.NilError(t, err)

		return doc.ID
	}

	templateFile := newFile()

	template, err := s.client.Template.Create().
		SetName(gofakeit.Name()).
		SetKind(enums.TemplateKindTrustCenterNda).
		SetTrustCenterID(trustCenter.ID).
		SetJsonconfig(map[string]any{"key": "value"}).
		AddFileIDs(templateFile.ID).
		Save(ctx)
	assert.NilError(t, err)

	return accessGrantFixture{
		ctx:            ctx,
		userID:         owner.ID,
		orgID:          orgID,
		trustCenterID:  trustCenter.ID,
		templateID:     template.ID,
		templateFileID: templateFile.ID,
		autoDocID:      newDoc(enums.TrustCenterDocumentVisibilityProtected, enums.AccessGrantApprovalMethodAutomatic),
		manualDocID:    newDoc(enums.TrustCenterDocumentVisibilityProtected, enums.AccessGrantApprovalMethodManual),
		publicDocID:    newDoc(enums.TrustCenterDocumentVisibilityPubliclyVisible, enums.AccessGrantApprovalMethodAutomatic),
	}
}

// isGrantee reports whether the credential of the grant is a grantee of the document
func (s *HookTestSuite) isGrantee(grantID, docID string) bool {
	t := s.T()
	t.Helper()

	allowed, err := s.client.Authz.CheckAccessHighConsistency(context.Background(), fgax.AccessCheck{
		SubjectID:   hooks.AccessGrantSubject(grantID),
		SubjectType: auth.UserSubjectType,
		Relation:    "grantee",
		ObjectID:    docID,
		ObjectType:  fgax.Kind(trustcenterdoc.Label),
	})
	assert.NilError(t, err)

	return allowed
}

// activeGrantDocIDs returns the documents an access grant actively names
func (s *HookTestSuite) activeGrantDocIDs(ctx context.Context, grantID string) []string {
	t := s.T()
	t.Helper()

	var ids []string

	err := s.client.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grantID), accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive)).
		Select(accessgrantdocument.FieldTrustCenterDocID).
		Scan(ctx, &ids)
	assert.NilError(t, err)

	return ids
}

func TestHookAccessGrantLifecycle(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	email := gofakeit.Email()

	grant, err := s.client.AccessGrant.Create().
		SetOwnerID(f.orgID).
		SetTrustCenterID(f.trustCenterID).
		SetEmail(email).
		SetScope(enums.AccessGrantScopeSelected).
		AddTrustCenterDocIDs(f.manualDocID).
		Save(f.ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.AccessGrantStatusPending, grant.Status))

	t.Run("a pending grant names its documents but gives no access", func(t *testing.T) {
		s := s.withT(t)

		assert.Check(t, is.Len(s.activeGrantDocIDs(f.ctx, grant.ID), 0))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("a document that is not protected cannot be named", func(t *testing.T) {
		err := s.client.AccessGrant.UpdateOneID(grant.ID).AddTrustCenterDocIDs(f.publicDocID).Exec(f.ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDocumentNotGrantable))

		_, err = s.client.AccessGrant.Create().
			SetOwnerID(f.orgID).
			SetTrustCenterID(f.trustCenterID).
			SetEmail(gofakeit.Email()).
			AddTrustCenterDocIDs(f.publicDocID).
			Save(f.ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDocumentNotGrantable))
	})

	t.Run("status cannot be changed for more than one grant at a time", func(t *testing.T) {
		err := s.client.AccessGrant.Update().
			Where(accessgrant.ID(grant.ID)).
			SetStatus(enums.AccessGrantStatusActive).
			Exec(f.ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrAccessGrantBulkStatus))
	})

	t.Run("approval activates the grant and its documents", func(t *testing.T) {
		s := s.withT(t)

		approved, err := s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusActive).Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, approved.Status))
		assert.Check(t, approved.GrantedAt != nil)
		assert.Assert(t, approved.ApprovalMethod != nil)
		assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodManual, *approved.ApprovalMethod))
		assert.Assert(t, approved.GrantedByUserID != nil)
		assert.Check(t, is.Equal(f.userID, *approved.GrantedByUserID))

		assert.Check(t, is.DeepEqual([]string{f.manualDocID}, s.activeGrantDocIDs(f.ctx, grant.ID)))
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))
	})

	t.Run("a document added to an active grant is active at once", func(t *testing.T) {
		s := s.withT(t)

		err := s.client.AccessGrant.UpdateOneID(grant.ID).AddTrustCenterDocIDs(f.autoDocID).Exec(f.ctx)
		assert.NilError(t, err)

		assert.Check(t, is.Len(s.activeGrantDocIDs(f.ctx, grant.ID), 2))
		assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
	})

	t.Run("revoking removes access and records the revocation", func(t *testing.T) {
		s := s.withT(t)

		revoked, err := s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusRevoked).Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, revoked.RevokedAt != nil)
		assert.Assert(t, revoked.RevokedByUserID != nil)
		assert.Check(t, is.Equal(f.userID, *revoked.RevokedByUserID))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("approving again clears the revocation", func(t *testing.T) {
		s := s.withT(t)

		restored, err := s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusActive).Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, restored.RevokedAt == nil)
		assert.Check(t, restored.RevokedByUserID == nil)
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("deleting the grant removes access", func(t *testing.T) {
		s := s.withT(t)

		assert.NilError(t, s.client.AccessGrant.DeleteOneID(grant.ID).Exec(f.ctx))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))
	})
}

func TestHookAccessGrantAllDocuments(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	grant, err := s.client.AccessGrant.Create().
		SetOwnerID(f.orgID).
		SetTrustCenterID(f.trustCenterID).
		SetEmail(gofakeit.Email()).
		SetStatus(enums.AccessGrantStatusActive).
		Save(f.ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
	assert.Check(t, grant.GrantedAt != nil)

	// a grant for all documents covers the automatically approved ones only
	assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
	assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))

	t.Run("a document that stops being approved automatically leaves the grant", func(t *testing.T) {
		s := s.withT(t)

		err := s.client.TrustCenterDoc.UpdateOneID(f.autoDocID).
			SetApprovalMethod(enums.AccessGrantApprovalMethodManual).
			Exec(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))
	})

	t.Run("a deleted document leaves the grant", func(t *testing.T) {
		assert.NilError(t, s.client.TrustCenterDoc.DeleteOneID(f.manualDocID).Exec(f.ctx))
	})
}

func TestHookTrustCenterNDARequestCreate(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	newRequest := func() *generated.TrustCenterNDARequestCreate {
		return s.client.TrustCenterNDARequest.Create().
			SetTrustCenterID(f.trustCenterID).
			SetFirstName(gofakeit.FirstName()).
			SetLastName(gofakeit.LastName())
	}

	t.Run("limited access requires a document", func(t *testing.T) {
		_, err := newRequest().
			SetEmail(gofakeit.Email()).
			SetAccessLevel(enums.TrustCenterNDARequestAccessLevelLimited).
			Save(f.ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDocumentsRequired))
	})

	t.Run("a document that is not protected cannot be requested", func(t *testing.T) {
		_, err := newRequest().
			SetEmail(gofakeit.Email()).
			AddTrustCenterDocIDs(f.publicDocID).
			Save(f.ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDocumentNotGrantable))
	})

	t.Run("an anonymous requester cannot set the status", func(t *testing.T) {
		anon := auth.NewTrustCenterCaller(f.orgID, authmanager.AnonTrustCenterJWTPrefix+ulids.New().String(), "Anonymous User", "")
		anonCtx := auth.ActiveTrustCenterIDKey.Set(auth.WithCaller(f.ctx, anon), f.trustCenterID)
		anonCtx = auth.WithCallerCapabilities(anonCtx, auth.CapBypassFeatureCheck)

		_, err := newRequest().
			SetEmail(gofakeit.Email()).
			SetStatus(enums.TrustCenterNDARequestStatusApproved).
			Save(anonCtx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrNDARequestStatusNotAllowed))
	})

	t.Run("a repeat request returns the request the email already has", func(t *testing.T) {
		email := gofakeit.Email()

		first, err := newRequest().SetEmail(email).Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, first.Status))

		repeat, err := newRequest().SetEmail(email).Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(first.ID, repeat.ID))
	})

	t.Run("a request recorded as signed gives a grant for all documents", func(t *testing.T) {
		s := s.withT(t)

		request, err := newRequest().
			SetEmail(gofakeit.Email()).
			SetStatus(enums.TrustCenterNDARequestStatusSigned).
			Save(f.ctx)
		assert.NilError(t, err)

		request, err = s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
		assert.NilError(t, err)
		assert.Check(t, request.SignedAt != nil)
		assert.Assert(t, request.AccessGrantID != nil)

		grant, err := s.client.AccessGrant.Get(f.ctx, *request.AccessGrantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
		assert.Check(t, grant.AgreementSignedAt != nil)
		assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
	})

	t.Run("recording a signature for an email that has a request signs that request", func(t *testing.T) {
		email := gofakeit.Email()

		first, err := newRequest().SetEmail(email).Save(f.ctx)
		assert.NilError(t, err)

		// the existing request is updated on the transaction of the request
		signed, err := enttx.WithTx(f.ctx, s.client, func(ctx context.Context, tx *generated.Tx) (*generated.TrustCenterNDARequest, error) {
			return tx.TrustCenterNDARequest.Create().
				SetTrustCenterID(f.trustCenterID).
				SetFirstName(gofakeit.FirstName()).
				SetLastName(gofakeit.LastName()).
				SetEmail(email).
				SetStatus(enums.TrustCenterNDARequestStatusSigned).
				Save(ctx)
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(first.ID, signed.ID))
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, signed.Status))
	})

	t.Run("a signed request widens the active grant the email already has", func(t *testing.T) {
		s := s.withT(t)

		email := gofakeit.Email()

		grant, err := s.client.AccessGrant.Create().
			SetOwnerID(f.orgID).
			SetTrustCenterID(f.trustCenterID).
			SetEmail(email).
			SetScope(enums.AccessGrantScopeSelected).
			SetStatus(enums.AccessGrantStatusActive).
			AddTrustCenterDocIDs(f.manualDocID).
			Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))

		request, err := newRequest().
			SetEmail(email).
			SetStatus(enums.TrustCenterNDARequestStatusSigned).
			Save(f.ctx)
		assert.NilError(t, err)

		request, err = s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
		assert.NilError(t, err)
		assert.Assert(t, request.AccessGrantID != nil)
		assert.Check(t, is.Equal(grant.ID, *request.AccessGrantID))

		grant, err = s.client.AccessGrant.Get(f.ctx, grant.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
		assert.Check(t, grant.AgreementSignedAt != nil)
		assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})
}

func TestHookTrustCenterNDARequestApproval(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	email := gofakeit.Email()

	request, err := s.client.TrustCenterNDARequest.Create().
		SetTrustCenterID(f.trustCenterID).
		SetFirstName(gofakeit.FirstName()).
		SetLastName(gofakeit.LastName()).
		SetEmail(email).
		SetAccessLevel(enums.TrustCenterNDARequestAccessLevelLimited).
		AddTrustCenterDocIDs(f.manualDocID).
		Save(f.ctx)
	assert.NilError(t, err)

	approved, err := s.client.TrustCenterNDARequest.UpdateOneID(request.ID).
		SetStatus(enums.TrustCenterNDARequestStatusApproved).
		Save(f.ctx)
	assert.NilError(t, err)
	assert.Check(t, approved.ApprovedAt != nil)
	assert.Assert(t, approved.ApprovedByUserID != nil)
	assert.Check(t, is.Equal(f.userID, *approved.ApprovedByUserID))
	assert.Check(t, approved.AccessGrantID == nil)

	signed, err := s.client.TrustCenterNDARequest.UpdateOneID(request.ID).
		SetStatus(enums.TrustCenterNDARequestStatusSigned).
		Save(f.ctx)
	assert.NilError(t, err)
	assert.Check(t, signed.SignedAt != nil)

	signed, err = s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
	assert.NilError(t, err)
	assert.Assert(t, signed.AccessGrantID != nil)

	grantID := *signed.AccessGrantID

	t.Run("signing gives a grant for the requested documents, approved the way the request was", func(t *testing.T) {
		s := s.withT(t)

		grant, err := s.client.AccessGrant.Get(f.ctx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantScopeSelected, grant.Scope))
		assert.Assert(t, grant.ApprovalMethod != nil)
		assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodManual, *grant.ApprovalMethod))
		assert.Assert(t, grant.GrantedByUserID != nil)
		assert.Check(t, is.Equal(f.userID, *grant.GrantedByUserID))

		assert.Check(t, is.DeepEqual([]string{f.manualDocID}, s.activeGrantDocIDs(f.ctx, grantID)))
		assert.Check(t, s.isGrantee(grantID, f.manualDocID))
		assert.Check(t, !s.isGrantee(grantID, f.autoDocID))
	})

	t.Run("a repeat request keeps a grant that still gives access", func(t *testing.T) {
		repeat, err := s.client.TrustCenterNDARequest.Create().
			SetTrustCenterID(f.trustCenterID).
			SetFirstName(gofakeit.FirstName()).
			SetLastName(gofakeit.LastName()).
			SetEmail(email).
			Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, repeat.Status))
	})

	t.Run("a repeat request after the grant is revoked goes back for approval", func(t *testing.T) {
		s := s.withT(t)

		assert.NilError(t, s.client.AccessGrant.UpdateOneID(grantID).SetStatus(enums.AccessGrantStatusRevoked).Exec(f.ctx))
		assert.Check(t, !s.isGrantee(grantID, f.manualDocID))

		// the existing request is updated on the transaction of the request
		reopened, err := enttx.WithTx(f.ctx, s.client, func(ctx context.Context, tx *generated.Tx) (*generated.TrustCenterNDARequest, error) {
			return tx.TrustCenterNDARequest.Create().
				SetTrustCenterID(f.trustCenterID).
				SetFirstName(gofakeit.FirstName()).
				SetLastName(gofakeit.LastName()).
				SetEmail(email).
				Save(ctx)
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(request.ID, reopened.ID))
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, reopened.Status))
	})

	t.Run("approving an already signed request restores its grant", func(t *testing.T) {
		s := s.withT(t)

		restored, err := s.client.TrustCenterNDARequest.UpdateOneID(request.ID).
			SetStatus(enums.TrustCenterNDARequestStatusApproved).
			Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, restored.Status))

		grant, err := s.client.AccessGrant.Get(f.ctx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, s.isGrantee(grantID, f.manualDocID))
	})

	t.Run("deleting the request revokes its grant", func(t *testing.T) {
		s := s.withT(t)

		assert.NilError(t, s.client.TrustCenterNDARequest.DeleteOneID(request.ID).Exec(f.ctx))

		grant, err := s.client.AccessGrant.Get(f.ctx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, grant.Status))
		assert.Check(t, !s.isGrantee(grantID, f.manualDocID))
	})
}

func TestHookDocumentDataTrustCenterNDASigningLink(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	email := gofakeit.Email()

	request, err := s.client.TrustCenterNDARequest.Create().
		SetTrustCenterID(f.trustCenterID).
		SetFirstName(gofakeit.FirstName()).
		SetLastName(gofakeit.LastName()).
		SetEmail(email).
		Save(f.ctx)
	assert.NilError(t, err)

	// signerCtx is a trust center credential for the subject and email, running as the resolver runs the signing;
	// anonymous callers only read nda requests back inside a mutation
	signerCtx := func(subjectID, subjectEmail string) context.Context {
		caller := auth.NewTrustCenterCaller(f.orgID, subjectID, "Anonymous User", subjectEmail)
		ctx := auth.ActiveTrustCenterIDKey.Set(auth.WithCaller(f.ctx, caller), f.trustCenterID)
		ctx = graphql.WithResponseContext(ctx, graphql.DefaultErrorPresenter, graphql.DefaultRecover)
		ctx = graphql.WithOperationContext(ctx, &graphql.OperationContext{Operation: &ast.OperationDefinition{Operation: ast.Mutation}})

		return auth.WithCallerCapabilities(ctx, hookTestCapabilities)
	}

	sign := func(subjectID, subjectEmail string) error {
		return s.client.DocumentData.Create().
			SetTemplateID(f.templateID).
			SetData(map[string]any{
				"pdf_file_id":     f.templateFileID,
				"trust_center_id": f.trustCenterID,
				"acknowledgment": map[string]any{
					"acknowledged": true,
					"fullName":     "Jane Doe",
					"signature":    "data:image/svg+xml;charset=utf-8",
					"signedAt":     "2026-11-16T14:30:00Z",
				},
				"signatory_info": map[string]any{
					"email":      subjectEmail,
					"first_name": "Jane",
					"last_name":  "Doe",
				},
				"signature_metadata": map[string]any{
					"ip_address": "192.168.1.100",
					"timestamp":  "2025-09-22T19:37:59.988Z",
					"pdf_hash":   ndaTemplateFileHash,
					"user_id":    subjectID,
				},
			}).
			Exec(signerCtx(subjectID, subjectEmail))
	}

	signingLink := authmanager.AnonTrustCenterJWTPrefix + request.ID

	setStatus := func(t *testing.T, status enums.TrustCenterNDARequestStatus) {
		t.Helper()

		assert.NilError(t, s.client.TrustCenterNDARequest.UpdateOneID(request.ID).SetStatus(status).Exec(f.ctx))
	}

	t.Run("a credential for an access grant cannot sign", func(t *testing.T) {
		err := sign(hooks.AccessGrantSubject(ulids.New().String()), email)
		assert.Check(t, is.ErrorIs(err, hooks.ErrNDASigningLinkRequired))
	})

	t.Run("a signing link for another request cannot sign", func(t *testing.T) {
		err := sign(authmanager.AnonTrustCenterJWTPrefix+ulids.New().String(), email)
		assert.Check(t, is.ErrorIs(err, hooks.ErrNDASigningLinkRequired))
	})

	t.Run("a signing link for another email cannot sign", func(t *testing.T) {
		err := sign(signingLink, gofakeit.Email())
		assert.Check(t, is.ErrorIs(err, hooks.ErrNDASigningLinkRequired))
	})

	t.Run("a request waiting for approval cannot be signed", func(t *testing.T) {
		setStatus(t, enums.TrustCenterNDARequestStatusNeedsApproval)

		err := sign(signingLink, email)
		assert.Check(t, is.ErrorIs(err, hooks.ErrNDARequestNotApproved))
	})

	t.Run("a signed request cannot be signed again", func(t *testing.T) {
		setStatus(t, enums.TrustCenterNDARequestStatusSigned)

		err := sign(signingLink, email)
		assert.Check(t, is.ErrorContains(err, "already signed"))
	})
}

func TestHookAccessGrantDocuments(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	newGrant := func(t *testing.T) *generated.AccessGrant {
		t.Helper()

		grant, err := s.client.AccessGrant.Create().
			SetOwnerID(f.orgID).
			SetTrustCenterID(f.trustCenterID).
			SetEmail(gofakeit.Email()).
			SetScope(enums.AccessGrantScopeSelected).
			Save(f.ctx)
		assert.NilError(t, err)

		return grant
	}

	grantRows := func(t *testing.T, grantID string) []*generated.AccessGrantDocument {
		t.Helper()

		rows, err := s.client.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grantID)).
			All(f.ctx)
		assert.NilError(t, err)

		return rows
	}

	protected := slices.Sorted(slices.Values([]string{f.autoDocID, f.manualDocID}))

	t.Run("documents added to a pending grant are named but give no access until it is approved", func(t *testing.T) {
		s := s.withT(t)
		grant := newGrant(t)

		err := hooks.AddAccessGrantDocuments(f.ctx, s.client, grant.ID, []string{f.autoDocID, f.manualDocID})
		assert.NilError(t, err)

		rows := grantRows(t, grant.ID)
		assert.Check(t, is.Len(rows, 2))

		for _, row := range rows {
			assert.Check(t, is.Equal(enums.AccessGrantStatusPending, row.Status))
			assert.Check(t, row.ApprovalMethod == nil)
			assert.Check(t, row.GrantedByUserID == nil)
			assert.Check(t, row.ApprovedAt == nil && row.GrantedAt == nil)
		}

		assert.Check(t, is.Len(s.activeGrantDocIDs(f.ctx, grant.ID), 0))
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))

		assert.NilError(t, s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusActive).Exec(f.ctx))

		active := s.activeGrantDocIDs(f.ctx, grant.ID)
		slices.Sort(active)
		assert.Check(t, is.DeepEqual(protected, active))
		assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("a document that cannot be named among several adds none of them", func(t *testing.T) {
		s := s.withT(t)
		grant := newGrant(t)

		assert.NilError(t, s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusActive).Exec(f.ctx))

		err := hooks.AddAccessGrantDocuments(f.ctx, s.client, grant.ID, []string{f.autoDocID, f.manualDocID, f.publicDocID})
		assert.Check(t, is.ErrorIs(err, hooks.ErrDocumentNotGrantable))

		assert.Check(t, is.Len(grantRows(t, grant.ID), 0))
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))
	})

	grant := newGrant(t)

	assert.NilError(t, s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusActive).Exec(f.ctx))

	t.Run("documents added to an active grant are active at once, with one row for each", func(t *testing.T) {
		s := s.withT(t)

		// a document given more than once is added once
		err := hooks.AddAccessGrantDocuments(f.ctx, s.client, grant.ID, []string{f.autoDocID, f.manualDocID, f.autoDocID})
		assert.NilError(t, err)

		rows := grantRows(t, grant.ID)
		assert.Check(t, is.Len(rows, 2))

		rowIDs := lo.Map(rows, func(row *generated.AccessGrantDocument, _ int) string { return row.ID })
		assert.Check(t, is.Len(lo.Uniq(rowIDs), len(rows)))

		for _, row := range rows {
			assert.Check(t, is.Equal(enums.AccessGrantStatusActive, row.Status))
			assert.Assert(t, row.ApprovalMethod != nil && row.GrantedByUserID != nil)
			assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodManual, *row.ApprovalMethod))
			assert.Check(t, is.Equal(f.userID, *row.GrantedByUserID))
			assert.Check(t, row.ApprovedAt != nil && row.GrantedAt != nil)
		}

		active := s.activeGrantDocIDs(f.ctx, grant.ID)
		slices.Sort(active)
		assert.Check(t, is.DeepEqual(protected, active))
		assert.Check(t, s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("adding a document the grant already names changes nothing", func(t *testing.T) {
		s := s.withT(t)

		err := hooks.AddAccessGrantDocuments(f.ctx, s.client, grant.ID, []string{f.manualDocID})
		assert.NilError(t, err)

		assert.Check(t, is.Len(grantRows(t, grant.ID), 2))
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})

	t.Run("several documents are removed in one call", func(t *testing.T) {
		s := s.withT(t)

		err := hooks.RemoveAccessGrantDocuments(f.ctx, s.client, grant.ID, []string{f.autoDocID, f.manualDocID})
		assert.NilError(t, err)

		assert.Check(t, is.Len(grantRows(t, grant.ID), 0))
		assert.Check(t, !s.isGrantee(grant.ID, f.autoDocID))
		assert.Check(t, !s.isGrantee(grant.ID, f.manualDocID))
	})
}
