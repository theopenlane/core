package hooks

import (
	"context"
	"slices"
	"strings"
	"time"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/contextx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthtoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/pkg/federaldomains"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
)

const (
	// accessGrantObjectType is the fga object type of an access grant
	accessGrantObjectType = accessgrant.Label
	// trustCenterObjectType is the fga object type of a trust center
	trustCenterObjectType = trustcenter.Label
	// trustCenterDocObjectType is the fga object type of a trust center document
	trustCenterDocObjectType = trustcenterdoc.Label
	// granteeRelation relates the grantee to an active grant
	granteeRelation = "grantee"
	// grantRelation relates a grant to the trust center it belongs to
	grantRelation = "grant"
	// allDocumentsGrantRelation relates a grant for all documents to its trust center
	allDocumentsGrantRelation = "all_documents_grant"
	// grantParentRelation relates a grant to a document it names
	grantParentRelation = "grant_parent"
	// individuallyGrantableRelation flags a protected document as one a grant may name
	individuallyGrantableRelation = "individually_grantable"
	// fullGrantIncludedRelation flags a protected document as included in grants for all documents
	fullGrantIncludedRelation = "full_grant_included"
)

// AccessGrantSubject returns the anonymous identity carried by a credential issued for the grant
func AccessGrantSubject(grantID string) string {
	return authmanager.AnonAccessGrantJWTPrefix + grantID
}

// HookAccessGrant validates the documents of an access grant, records status changes and document decisions, and syncs its tuples
func HookAccessGrant() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.AccessGrantFunc(func(ctx context.Context, m *generated.AccessGrantMutation) (generated.Value, error) {
			if m.Op().Is(ent.OpCreate) {
				if email, ok := m.Email(); ok {
					email = strings.ToLower(email)
					m.SetEmail(email)

					setAccessGrantAgency(m, email)
				}
			}

			before, err := accessGrantsFromMutation(ctx, m)
			if err != nil {
				return nil, err
			}

			if !isDeleteOp(ctx, m) {
				if err := applyAccessGrantStatus(ctx, m); err != nil {
					return nil, err
				}
			}

			added := detachAddedAccessGrantDocuments(m)

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			ids := lo.Map(before, func(g *generated.AccessGrant, _ int) string { return g.ID })
			if created, ok := v.(*generated.AccessGrant); ok && m.Op().Is(ent.OpCreate) {
				ids = []string{created.ID}
			}

			var after []*generated.AccessGrant

			if !isDeleteOp(ctx, m) {
				if err := addAccessGrantDocuments(ctx, m.Client(), ids, added); err != nil {
					return nil, err
				}

				if err := applyAccessGrantDocumentChanges(ctx, m, ids, added); err != nil {
					return nil, err
				}

				if err := settleAccessGrantDocuments(ctx, m.Client(), ids); err != nil {
					return nil, err
				}

				after, err = loadAccessGrants(ctx, m.Client(), ids)
				if err != nil {
					return nil, err
				}

				if status, ok := m.Status(); ok && status == enums.AccessGrantStatusRevoked {
					if err := revokeAccessGrantTokens(ctx, m.Client(), ids); err != nil {
						return nil, err
					}
				}
			}

			if err := syncAccessGrantTuples(ctx, &m.Authz, before, after); err != nil {
				return nil, err
			}

			return v, nil
		})
	}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne|ent.OpDelete|ent.OpDeleteOne)
}

// setAccessGrantAgency records the federal agency the email domain of a new grant is registered to
func setAccessGrantAgency(m *generated.AccessGrantMutation, email string) {
	agency, federal := federaldomains.Lookup(ssoutils.EmailDomain(email))
	if !federal {
		return
	}

	m.SetAgency(agency.Name)

	if agency.SubAgency != "" {
		m.SetSubAgency(agency.SubAgency)
	}
}

// federalAccessApproved reports whether the grant is held by a federal agency and the approval rules give federal
// agencies access without a manual approval or a signed agreement
func federalAccessApproved(grant *generated.AccessGrant, rules models.TrustCenterNDARequestSetting) bool {
	return grant.Agency != "" && rules.ApproveFederalDomains
}

// federalAccessGrantIDs returns the grants held by a federal agency whose trust center approves federal domains
func federalAccessGrantIDs(ctx context.Context, client *generated.Client, grants []*generated.AccessGrant) ([]string, error) {
	federal := lo.Filter(grants, func(g *generated.AccessGrant, _ int) bool { return g.Agency != "" })
	if len(federal) == 0 {
		return nil, nil
	}

	trustCenterIDs := lo.Uniq(lo.Map(federal, func(g *generated.AccessGrant, _ int) string { return g.TrustCenterID }))

	settings, err := client.TrustCenterSetting.Query().
		Where(
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
			trustcentersetting.TrustCenterIDIn(trustCenterIDs...),
		).
		Select(trustcentersetting.FieldTrustCenterID, trustcentersetting.FieldAccessApprovalRules).
		All(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access approval rules of federal access grants")

		return nil, err
	}

	rules := lo.SliceToMap(settings, func(s *generated.TrustCenterSetting) (string, models.TrustCenterNDARequestSetting) {
		return s.TrustCenterID, s.AccessApprovalRules
	})

	return lo.FilterMap(federal, func(g *generated.AccessGrant, _ int) (string, bool) {
		return g.ID, federalAccessApproved(g, rules[g.TrustCenterID])
	}), nil
}

// accessGrantsFromMutation loads the grants an update or delete targets before the mutation runs
func accessGrantsFromMutation(ctx context.Context, m *generated.AccessGrantMutation) ([]*generated.AccessGrant, error) {
	if m.Op().Is(ent.OpCreate) {
		return nil, nil
	}

	ids, err := getMutationIDs(ctx, m)
	if err != nil {
		return nil, err
	}

	return loadAccessGrants(ctx, m.Client(), ids)
}

// loadAccessGrants loads grants with the documents they give access to
func loadAccessGrants(ctx context.Context, client *generated.Client, ids []string) ([]*generated.AccessGrant, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	grants, err := client.AccessGrant.Query().
		Where(accessgrant.IDIn(ids...)).
		WithAccessGrantDocuments(func(q *generated.AccessGrantDocumentQuery) {
			q.Where(accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive)).
				Select(accessgrantdocument.FieldAccessGrantID, accessgrantdocument.FieldTrustCenterDocID)
		}).
		All(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grants")

		return nil, err
	}

	return grants, nil
}

// AccessGrantDocumentApproval is how a flow approved the documents it adds to a grant, when the approver is not the caller
type AccessGrantDocumentApproval struct {
	// Method is how the documents were approved
	Method enums.AccessGrantApprovalMethod
	// UserID is the user who approved them, nil when no user did
	UserID *string
}

// AccessGrantDocumentChange is what a flow decides for documents of the one access grant it updates
type AccessGrantDocumentChange struct {
	// Request are the documents asked for, they wait for a user unless they are approved as well
	Request []string
	// Approve are the documents approved for the grant
	Approve []string
	// Decline are the documents declined or revoked for the grant
	Decline []string
}

// accessGrantPromotion marks the update that activates a grant because one of its documents became active
type accessGrantPromotion struct{}

// accessGrantDocumentApproval returns how documents approved by the mutation are recorded
func accessGrantDocumentApproval(ctx context.Context) AccessGrantDocumentApproval {
	if approval, ok := contextx.From[AccessGrantDocumentApproval](ctx); ok {
		return approval
	}

	if userID, isUser := approvingUserID(ctx); isUser {
		return AccessGrantDocumentApproval{Method: enums.AccessGrantApprovalMethodManual, UserID: &userID}
	}

	return AccessGrantDocumentApproval{Method: enums.AccessGrantApprovalMethodAutomatic}
}

// detachAddedAccessGrantDocuments takes the documents a mutation adds off the mutation and returns them.
// The generated edge writes every row it adds in one mutation with the same id, so the hook adds them itself
func detachAddedAccessGrantDocuments(m *generated.AccessGrantMutation) []string {
	added := m.TrustCenterDocsIDs()
	if len(added) == 0 {
		return nil
	}

	removed, cleared := m.RemovedTrustCenterDocsIDs(), m.TrustCenterDocsCleared()

	m.ResetTrustCenterDocs()
	m.RemoveTrustCenterDocIDs(removed...)

	if cleared {
		m.ClearTrustCenterDocs()
	}

	return added
}

// addAccessGrantDocuments names the documents on every grant, each as a row of its own
func addAccessGrantDocuments(ctx context.Context, client *generated.Client, grantIDs, docIDs []string) error {
	if len(grantIDs) == 0 || len(docIDs) == 0 {
		return nil
	}

	rows := lo.FlatMap(grantIDs, func(grantID string, _ int) []*generated.AccessGrantDocumentCreate {
		return lo.Map(docIDs, func(docID string, _ int) *generated.AccessGrantDocumentCreate {
			return client.AccessGrantDocument.Create().SetAccessGrantID(grantID).SetTrustCenterDocID(docID)
		})
	})

	if err := client.AccessGrantDocument.CreateBulk(rows...).Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to add documents to access grant")

		return err
	}

	return nil
}

// applyAccessGrantDocumentChanges records the document decisions a grant mutation carries, added are the documents it added
func applyAccessGrantDocumentChanges(ctx context.Context, m *generated.AccessGrantMutation, grantIDs, added []string) error {
	// activating a grant for its first active document decides nothing about the other documents
	if _, promoted := contextx.From[accessGrantPromotion](ctx); promoted || len(grantIDs) == 0 {
		return nil
	}

	if change, ok := contextx.From[AccessGrantDocumentChange](ctx); ok {
		return decideAccessGrantDocuments(ctx, m.Client(), grantIDs, change)
	}

	// without a decision, an active grant approves its documents as they are added and all of them when it is approved
	status, statusSet := m.Status()
	approved := statusSet && status == enums.AccessGrantStatusActive

	if !approved && len(added) == 0 {
		return nil
	}

	waiting := []predicate.AccessGrantDocument{
		accessgrantdocument.AccessGrantIDIn(grantIDs...),
		accessgrantdocument.HasAccessGrantWith(accessgrant.StatusEQ(enums.AccessGrantStatusActive)),
	}

	if !approved {
		waiting = append(waiting, accessgrantdocument.TrustCenterDocIDIn(added...))
	}

	return approveAccessGrantDocuments(ctx, m.Client(), waiting...)
}

// decideAccessGrantDocuments returns revoked documents that are asked for again to pending, then approves and declines documents
func decideAccessGrantDocuments(ctx context.Context, client *generated.Client, grantIDs []string, change AccessGrantDocumentChange) error {
	internalCtx := auth.WithInternalOperationContext(ctx)

	if reopened := lo.Uniq(slices.Concat(change.Request, change.Approve)); len(reopened) > 0 {
		if err := client.AccessGrantDocument.Update().
			Where(
				accessgrantdocument.AccessGrantIDIn(grantIDs...),
				accessgrantdocument.TrustCenterDocIDIn(reopened...),
				accessgrantdocument.StatusEQ(enums.AccessGrantStatusRevoked),
			).
			SetStatus(enums.AccessGrantStatusPending).
			ClearApprovedAt().
			ClearApprovalMethod().
			ClearGrantedByUserID().
			ClearGrantedAt().
			ClearRevokedAt().
			ClearRevokedByUserID().
			Exec(internalCtx); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to return access grant documents to pending")

			return err
		}
	}

	if len(change.Approve) > 0 {
		if err := approveAccessGrantDocuments(ctx, client,
			accessgrantdocument.AccessGrantIDIn(grantIDs...),
			accessgrantdocument.TrustCenterDocIDIn(change.Approve...),
		); err != nil {
			return err
		}
	}

	if len(change.Decline) == 0 {
		return nil
	}

	decline := client.AccessGrantDocument.Update().
		Where(
			accessgrantdocument.AccessGrantIDIn(grantIDs...),
			accessgrantdocument.TrustCenterDocIDIn(change.Decline...),
			accessgrantdocument.StatusNEQ(enums.AccessGrantStatusRevoked),
		).
		SetStatus(enums.AccessGrantStatusRevoked).
		SetRevokedAt(time.Now())

	if userID, isUser := approvingUserID(ctx); isUser {
		decline.SetRevokedByUserID(userID)
	}

	if err := decline.Exec(internalCtx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to decline access grant documents")

		return err
	}

	return nil
}

// approveAccessGrantDocuments records the approval of the matching documents that still wait for one
func approveAccessGrantDocuments(ctx context.Context, client *generated.Client, waiting ...predicate.AccessGrantDocument) error {
	approval := accessGrantDocumentApproval(ctx)

	waiting = append(waiting,
		accessgrantdocument.StatusEQ(enums.AccessGrantStatusPending),
		accessgrantdocument.ApprovedAtIsNil(),
	)

	if err := client.AccessGrantDocument.Update().
		Where(waiting...).
		SetApprovedAt(time.Now()).
		SetApprovalMethod(approval.Method).
		SetNillableGrantedByUserID(approval.UserID).
		Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to approve access grant documents")

		return err
	}

	return nil
}

// settleAccessGrantDocuments is the only place a document of a grant becomes active: it is approved, protected and,
// when it requires an agreement and the grant came from an access request, the agreement is signed or waived for a
// federal agency.
// A pending grant becomes active with its first active document
func settleAccessGrantDocuments(ctx context.Context, client *generated.Client, grantIDs []string) error {
	if len(grantIDs) == 0 {
		return nil
	}

	readCtx := auth.WithInternalReadContext(ctx)

	grants, err := client.AccessGrant.Query().
		Where(accessgrant.IDIn(grantIDs...)).
		Select(accessgrant.FieldID, accessgrant.FieldStatus, accessgrant.FieldAgreementSignedAt, accessgrant.FieldAgency, accessgrant.FieldTrustCenterID).
		All(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grants to settle")

		return err
	}

	// a grant an access request led to waits for the signature of the requester, any other grant was given by a user directly
	requested, err := client.TrustCenterNDARequest.Query().
		Where(trustcenterndarequest.AccessGrantIDIn(grantIDs...)).
		Select(trustcenterndarequest.FieldAccessGrantID).
		Strings(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access requests of access grants to settle")

		return err
	}

	federal, err := federalAccessGrantIDs(ctx, client, grants)
	if err != nil {
		return err
	}

	agreed := lo.FilterMap(grants, func(g *generated.AccessGrant, _ int) (string, bool) {
		return g.ID, g.AgreementSignedAt != nil || !lo.Contains(requested, g.ID) || lo.Contains(federal, g.ID)
	})

	agreementMet := accessgrantdocument.HasTrustCenterDocWith(trustcenterdoc.AgreementRequired(false))
	if len(agreed) > 0 {
		agreementMet = accessgrantdocument.Or(agreementMet, accessgrantdocument.AccessGrantIDIn(agreed...))
	}

	if err := client.AccessGrantDocument.Update().
		Where(
			accessgrantdocument.AccessGrantIDIn(grantIDs...),
			accessgrantdocument.StatusEQ(enums.AccessGrantStatusPending),
			accessgrantdocument.ApprovedAtNotNil(),
			accessgrantdocument.HasTrustCenterDocWith(trustcenterdoc.VisibilityEQ(enums.TrustCenterDocumentVisibilityProtected)),
			agreementMet,
		).
		SetStatus(enums.AccessGrantStatusActive).
		SetGrantedAt(time.Now()).
		Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to activate access grant documents")

		return err
	}

	for _, grant := range grants {
		if grant.Status != enums.AccessGrantStatusPending {
			continue
		}

		if err := promoteAccessGrant(ctx, client, grant.ID); err != nil {
			return err
		}
	}

	return nil
}

// promoteAccessGrant activates a pending grant that has an active document, approved the way that document was
func promoteAccessGrant(ctx context.Context, client *generated.Client, grantID string) error {
	first, err := client.AccessGrantDocument.Query().
		Where(
			accessgrantdocument.AccessGrantID(grantID),
			accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive),
		).
		Order(accessgrantdocument.ByApprovedAt()).
		First(auth.WithInternalReadContext(ctx))

	switch {
	case generated.IsNotFound(err):
		return nil
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load active access grant documents")

		return err
	}

	if err := client.AccessGrant.UpdateOneID(grantID).
		SetStatus(enums.AccessGrantStatusActive).
		SetApprovalMethod(lo.FromPtrOr(first.ApprovalMethod, enums.AccessGrantApprovalMethodAutomatic)).
		SetNillableGrantedByUserID(first.GrantedByUserID).
		Exec(contextx.With(ctx, accessGrantPromotion{})); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to activate access grant for its first active document")

		return err
	}

	return nil
}

// checkGrantableDocuments verifies every document belongs to the trust center and is protected
func checkGrantableDocuments(ctx context.Context, client *generated.Client, trustCenterID string, docIDs []string) error {
	docIDs = lo.Uniq(docIDs)

	grantable, err := grantableDocumentIDs(ctx, client, trustCenterID, docIDs)
	if err != nil {
		return err
	}

	if len(grantable) != len(docIDs) {
		return ErrDocumentNotGrantable
	}

	return nil
}

// grantableDocumentIDs returns the documents that belong to the trust center and are protected
func grantableDocumentIDs(ctx context.Context, client *generated.Client, trustCenterID string, docIDs []string) ([]string, error) {
	if len(docIDs) == 0 || trustCenterID == "" {
		return nil, nil
	}

	ids, err := client.TrustCenterDoc.Query().
		Where(
			trustcenterdoc.IDIn(docIDs...),
			trustcenterdoc.TrustCenterID(trustCenterID),
			trustcenterdoc.VisibilityEQ(enums.TrustCenterDocumentVisibilityProtected),
		).
		IDs(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load grantable trust center documents")

		return nil, err
	}

	return ids, nil
}

// applyAccessGrantStatus records who approved or revoked the grant and when
func applyAccessGrantStatus(ctx context.Context, m *generated.AccessGrantMutation) error {
	status, statusSet := m.Status()
	if !statusSet {
		return nil
	}

	if m.Op().Is(ent.OpUpdate) {
		return ErrAccessGrantBulkStatus
	}

	now := time.Now()

	switch status {
	case enums.AccessGrantStatusRevoked:
		m.SetRevokedAt(now)

		if userID, ok := approvingUserID(ctx); ok {
			m.SetRevokedByUserID(userID)
		}
	case enums.AccessGrantStatusActive:
		if _, ok := m.GrantedAt(); !ok {
			m.SetGrantedAt(now)
		}

		method, ok := m.ApprovalMethod()
		if !ok {
			method = enums.AccessGrantApprovalMethodManual
			m.SetApprovalMethod(method)
		}

		// the approver is recorded for a manual approval, an earlier approver never carries over
		if _, ok := m.GrantedByUserID(); !ok {
			userID, isUser := approvingUserID(ctx)

			switch {
			case isUser && method == enums.AccessGrantApprovalMethodManual:
				m.SetGrantedByUserID(userID)
			case m.Op().Is(ent.OpUpdateOne):
				m.ClearGrantedByUserID()
			}
		}

		m.ClearRevokedAt()
		m.ClearRevokedByUserID()
	}

	return nil
}

// revokeAccessGrantTokens consumes every outstanding token issued for the grants, so approving a revoked grant again
// does not make them usable
func revokeAccessGrantTokens(ctx context.Context, client *generated.Client, grantIDs []string) error {
	if err := client.OauthToken.Update().
		Where(
			oauthtoken.AccessGrantIDIn(grantIDs...),
			oauthtoken.ConsumedAtIsNil(),
		).
		SetConsumedAt(time.Now()).
		Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to revoke access grant tokens")

		return ErrInternalServerError
	}

	return nil
}

// approvingUserID returns the user making the request, anonymous and service callers are not users
func approvingUserID(ctx context.Context) (string, bool) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok || caller.SubjectID == "" || caller.IsAnonymous() || auth.IsUserlessContext(ctx) {
		return "", false
	}

	return caller.SubjectID, true
}

// accessGrantTuples returns every tuple a grant holds, the grantee tuple only while it is active
func accessGrantTuples(grant *generated.AccessGrant) []fgax.TupleKey {
	grantTuple := func(relation, objectType, objectID string) fgax.TupleKey {
		return fgax.GetTupleKey(fgax.TupleRequest{
			SubjectID:   grant.ID,
			SubjectType: accessGrantObjectType,
			ObjectID:    objectID,
			ObjectType:  objectType,
			Relation:    relation,
		})
	}

	var tuples []fgax.TupleKey

	if grant.TrustCenterID != "" {
		tuples = append(tuples, grantTuple(grantRelation, trustCenterObjectType, grant.TrustCenterID))

		if grant.Scope == enums.AccessGrantScopeAll {
			tuples = append(tuples, grantTuple(allDocumentsGrantRelation, trustCenterObjectType, grant.TrustCenterID))
		}
	}

	for _, doc := range grant.Edges.AccessGrantDocuments {
		tuples = append(tuples, grantTuple(grantParentRelation, trustCenterDocObjectType, doc.TrustCenterDocID))
	}

	if grant.Status == enums.AccessGrantStatusActive {
		tuples = append(tuples, fgax.GetTupleKey(fgax.TupleRequest{
			SubjectID:   AccessGrantSubject(grant.ID),
			SubjectType: auth.UserSubjectType,
			ObjectID:    grant.ID,
			ObjectType:  accessGrantObjectType,
			Relation:    granteeRelation,
		}))
	}

	return tuples
}

// syncAccessGrantTuples writes the tuples the grants hold after a mutation and deletes the ones they no longer hold
func syncAccessGrantTuples(ctx context.Context, authz *fgax.Client, before, after []*generated.AccessGrant) error {
	writes := lo.FlatMap(after, func(g *generated.AccessGrant, _ int) []fgax.TupleKey { return accessGrantTuples(g) })
	held := lo.FlatMap(before, func(g *generated.AccessGrant, _ int) []fgax.TupleKey { return accessGrantTuples(g) })

	keep := lo.SliceToMap(writes, func(t fgax.TupleKey) (string, struct{}) { return tupleIdentity(t), struct{}{} })
	deletes := lo.Filter(held, func(t fgax.TupleKey, _ int) bool {
		_, ok := keep[tupleIdentity(t)]

		return !ok
	})

	if _, err := authz.WriteTupleKeys(ctx, writes, deletes); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to sync access grant relationship tuples")

		return ErrInternalServerError
	}

	return nil
}

// tupleIdentity returns a comparable identity for a tuple
func tupleIdentity(t fgax.TupleKey) string {
	return strings.Join([]string{t.Subject.String(), string(t.Relation), t.Object.String()}, "|")
}

// trustCenterDocFlagTuple returns the wildcard tuple that flags a document for one of the grant relations
func trustCenterDocFlagTuple(docID, relation string) fgax.TupleKey {
	return fgax.GetTupleKey(fgax.TupleRequest{
		SubjectID:   fgax.Wildcard,
		SubjectType: auth.UserSubjectType,
		ObjectID:    docID,
		ObjectType:  trustCenterDocObjectType,
		Relation:    relation,
	})
}

// TrustCenterDocGrantTuples returns the grant flag tuples a document should and should not hold
func TrustCenterDocGrantTuples(doc *generated.TrustCenterDoc) (writes, deletes []fgax.TupleKey) {
	protected := doc.Visibility == enums.TrustCenterDocumentVisibilityProtected

	flags := map[string]bool{
		individuallyGrantableRelation: protected,
		fullGrantIncludedRelation:     protected && doc.ApprovalMethod == enums.AccessGrantApprovalMethodAutomatic,
	}

	for relation, held := range flags {
		tuple := trustCenterDocFlagTuple(doc.ID, relation)

		if held {
			writes = append(writes, tuple)

			continue
		}

		deletes = append(deletes, tuple)
	}

	return writes, deletes
}

// HookTrustCenterDocGrantAccess syncs the grant flags of a document with its visibility and approval method
func HookTrustCenterDocGrantAccess() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.TrustCenterDocFunc(func(ctx context.Context, m *generated.TrustCenterDocMutation) (generated.Value, error) {
			var (
				ids []string
				err error
			)

			if !m.Op().Is(ent.OpCreate) {
				ids, err = getMutationIDs(ctx, m)
				if err != nil {
					return nil, err
				}
			}

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			var writes, deletes []fgax.TupleKey

			switch {
			case isDeleteOp(ctx, m):
				for _, id := range ids {
					deletes = append(deletes, trustCenterDocFlagTuple(id, individuallyGrantableRelation), trustCenterDocFlagTuple(id, fullGrantIncludedRelation))
				}
			default:
				// inner hooks can change the visibility, so the mutation is read after it has run
				_, visibilitySet := m.Visibility()
				_, approvalSet := m.ApprovalMethod()

				if !m.Op().Is(ent.OpCreate) && !visibilitySet && !approvalSet {
					return v, nil
				}

				if created, ok := v.(*generated.TrustCenterDoc); ok && m.Op().Is(ent.OpCreate) {
					ids = []string{created.ID}
				}

				docs, err := m.Client().TrustCenterDoc.Query().
					Where(trustcenterdoc.IDIn(ids...)).
					Select(trustcenterdoc.FieldID, trustcenterdoc.FieldVisibility, trustcenterdoc.FieldApprovalMethod).
					All(auth.WithInternalReadContext(ctx))
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("failed to load trust center docs for grant flags")

					return nil, err
				}

				for _, doc := range docs {
					docWrites, docDeletes := TrustCenterDocGrantTuples(doc)
					writes = append(writes, docWrites...)
					deletes = append(deletes, docDeletes...)
				}
			}

			if _, err := m.Authz.WriteTupleKeys(ctx, writes, deletes); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("failed to sync trust center doc grant relationship tuples")

				return nil, ErrInternalServerError
			}

			return v, nil
		})
	}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne|ent.OpDelete|ent.OpDeleteOne)
}
