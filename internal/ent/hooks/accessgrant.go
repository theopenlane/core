package hooks

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

const (
	// accessGrantObjectType is the fga object type of an access grant
	accessGrantObjectType = "access_grant"
	// trustCenterObjectType is the fga object type of a trust center
	trustCenterObjectType = "trust_center"
	// trustCenterDocObjectType is the fga object type of a trust center document
	trustCenterDocObjectType = "trust_center_doc"
	// granteeRelation relates the person a grant is for to the grant, it exists only while the grant is active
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

// HookAccessGrant validates the documents an access grant names, records approval and revocation
// when the status changes, and keeps the authorization tuples of the grant in step with it
func HookAccessGrant() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.AccessGrantFunc(func(ctx context.Context, m *generated.AccessGrantMutation) (generated.Value, error) {
			if m.Op().Is(ent.OpCreate) {
				if email, ok := m.Email(); ok {
					m.SetEmail(strings.ToLower(email))
				}
			}

			before, err := accessGrantsFromMutation(ctx, m)
			if err != nil {
				return nil, err
			}

			if !isDeleteOp(ctx, m) {
				if err := checkAccessGrantDocuments(ctx, m, before); err != nil {
					return nil, err
				}

				if err := applyAccessGrantStatus(ctx, m); err != nil {
					return nil, err
				}
			}

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			ids := lo.Map(before, func(g *generated.AccessGrant, _ int) string { return g.ID })
			if created, ok := v.(*generated.AccessGrant); ok && m.Op().Is(ent.OpCreate) {
				ids = []string{created.ID}
			}

			// a deleted grant holds no tuples, so nothing is loaded for it
			var after []*generated.AccessGrant

			if !isDeleteOp(ctx, m) {
				after, err = loadAccessGrants(ctx, m.Client(), ids)
				if err != nil {
					return nil, err
				}
			}

			if err := syncAccessGrantTuples(ctx, &m.Authz, before, after); err != nil {
				return nil, err
			}

			return v, nil
		})
	}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne|ent.OpDelete|ent.OpDeleteOne)
}

// accessGrantsFromMutation loads the grants an update or delete targets as they are before the mutation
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

// loadAccessGrants loads grants with the IDs of the documents they name; deleted grants are not returned
func loadAccessGrants(ctx context.Context, client *generated.Client, ids []string) ([]*generated.AccessGrant, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	return client.AccessGrant.Query().
		Where(accessgrant.IDIn(ids...)).
		WithTrustCenterDocs(func(q *generated.TrustCenterDocQuery) {
			q.Select(trustcenterdoc.FieldID)
		}).
		All(auth.WithInternalReadContext(ctx))
}

// checkAccessGrantDocuments rejects documents added to a grant that it may not name
func checkAccessGrantDocuments(ctx context.Context, m *generated.AccessGrantMutation, before []*generated.AccessGrant) error {
	docIDs := m.TrustCenterDocsIDs()
	if len(docIDs) == 0 {
		return nil
	}

	if m.Op().Is(ent.OpCreate) {
		trustCenterID, _ := m.TrustCenterID()

		return checkGrantableDocuments(ctx, m.Client(), trustCenterID, docIDs)
	}

	for _, grant := range before {
		if err := checkGrantableDocuments(ctx, m.Client(), grant.TrustCenterID, docIDs); err != nil {
			return err
		}
	}

	return nil
}

// checkGrantableDocuments verifies every document belongs to the trust center, is protected, and may be
// granted individually, so a grant or request can never name a document of another trust center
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

// grantableDocumentIDs returns the documents that belong to the trust center, are protected, and may be granted individually
func grantableDocumentIDs(ctx context.Context, client *generated.Client, trustCenterID string, docIDs []string) ([]string, error) {
	if len(docIDs) == 0 || trustCenterID == "" {
		return nil, nil
	}

	return client.TrustCenterDoc.Query().
		Where(
			trustcenterdoc.IDIn(docIDs...),
			trustcenterdoc.TrustCenterID(trustCenterID),
			trustcenterdoc.VisibilityEQ(enums.TrustCenterDocumentVisibilityProtected),
			trustcenterdoc.AccessSettingNEQ(enums.AccessSettingFullOnly),
		).
		IDs(auth.WithInternalReadContext(ctx))
}

// applyAccessGrantStatus records the facts behind a status change. Approval and a signed agreement are
// separate facts: an approved grant that still needs its agreement stays pending, and becomes active
// when the agreement is recorded
func applyAccessGrantStatus(ctx context.Context, m *generated.AccessGrantMutation) error {
	status, statusSet := m.Status()
	_, signedSet := m.AgreementSignedAt()

	if !statusSet && !signedSet {
		return nil
	}

	if m.Op().Is(ent.OpUpdate) {
		return ErrAccessGrantBulkStatus
	}

	now := time.Now()

	switch {
	case statusSet && status == enums.AccessGrantStatusRevoked:
		m.SetRevokedAt(now)

		if userID, ok := approvingUserID(ctx); ok {
			m.SetRevokedByUserID(userID)
		}
	case statusSet && status == enums.AccessGrantStatusActive:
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

		awaiting, err := awaitingAgreement(ctx, m, signedSet)
		if err != nil {
			return err
		}

		if awaiting {
			m.SetStatus(enums.AccessGrantStatusPending)
		}
	case !statusSet && m.Op().Is(ent.OpUpdateOne):
		// an agreement recorded on an approved, pending grant completes it
		oldStatus, err := m.OldStatus(ctx)
		if err != nil {
			return err
		}

		grantedAt, err := m.OldGrantedAt(ctx)
		if err != nil {
			return err
		}

		if oldStatus == enums.AccessGrantStatusPending && grantedAt != nil {
			m.SetStatus(enums.AccessGrantStatusActive)
		}
	}

	return nil
}

// awaitingAgreement reports whether the grant requires an agreement that has not been signed
func awaitingAgreement(ctx context.Context, m *generated.AccessGrantMutation, signedInMutation bool) (bool, error) {
	if signedInMutation {
		return false, nil
	}

	if m.Op().Is(ent.OpCreate) {
		required, _ := m.AgreementRequired()

		return required, nil
	}

	required, err := m.OldAgreementRequired(ctx)
	if err != nil || !required {
		return false, err
	}

	signedAt, err := m.OldAgreementSignedAt(ctx)
	if err != nil {
		return false, err
	}

	return signedAt == nil, nil
}

// approvingUserID returns the user making the request, anonymous and service callers are not users
func approvingUserID(ctx context.Context) (string, bool) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok || caller.IsAnonymous() || caller.SubjectID == "" || caller.SubjectType() != auth.UserSubjectType {
		return "", false
	}

	return caller.SubjectID, true
}

// accessGrantTuples returns every tuple a grant holds: its link to the trust center, the documents it
// covers, and, only while it is active, the grantee tuple every access check resolves through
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

	for _, doc := range grant.Edges.TrustCenterDocs {
		tuples = append(tuples, grantTuple(grantParentRelation, trustCenterDocObjectType, doc.ID))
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

// syncAccessGrantTuples writes the tuples the grants hold after a mutation and deletes the ones they
// held before and no longer do, a deleted grant is absent from after and loses all of its tuples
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

// TrustCenterDocGrantTuples splits the grant flags of a document into the tuples it should hold and the
// ones it should not: only a protected document is covered by grants, its access setting decides
// whether grants may name it and whether grants for all documents include it
func TrustCenterDocGrantTuples(doc *generated.TrustCenterDoc) (writes, deletes []fgax.TupleKey) {
	protected := doc.Visibility == enums.TrustCenterDocumentVisibilityProtected

	flags := map[string]bool{
		individuallyGrantableRelation: protected && doc.AccessSetting != enums.AccessSettingFullOnly,
		fullGrantIncludedRelation:     protected && doc.AccessSetting != enums.AccessSettingIndividualOnly,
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

// HookTrustCenterDocGrantAccess keeps the grant flags of a document in step with its visibility and
// access setting, so hiding a document or changing its access setting takes effect on existing grants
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
				_, settingSet := m.AccessSetting()

				if !m.Op().Is(ent.OpCreate) && !visibilitySet && !settingSet {
					return v, nil
				}

				if created, ok := v.(*generated.TrustCenterDoc); ok && m.Op().Is(ent.OpCreate) {
					ids = []string{created.ID}
				}

				docs, err := m.Client().TrustCenterDoc.Query().
					Where(trustcenterdoc.IDIn(ids...)).
					Select(trustcenterdoc.FieldID, trustcenterdoc.FieldVisibility, trustcenterdoc.FieldAccessSetting).
					All(auth.WithInternalReadContext(ctx))
				if err != nil {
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
