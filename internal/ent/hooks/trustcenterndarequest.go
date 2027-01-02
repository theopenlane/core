package hooks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/groupmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/template"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/ent/tx"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/core/v2/pkg/federaldomains"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/contextx"
)

// HookTrustCenterNDARequestCreate handles new NDA request creation
func HookTrustCenterNDARequestCreate() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.TrustCenterNDARequestFunc(func(ctx context.Context, m *generated.TrustCenterNDARequestMutation) (generated.Value, error) {
			trustCenterID, ok := m.TrustCenterID()
			if !ok || trustCenterID == "" {
				logx.FromContext(ctx).Error().Msg("trust center ID is required for NDA request")

				return nil, ErrTrustCenterIDRequired
			}

			// do not allow any status other than the default requested from anon users
			// intentionally using wide-ranging IsAnonymousFromContext and not trust center specific
			// to ensure other anon user types also cannot set this with an anon token
			requestedStatus, _ := m.Status()
			if requestedStatus != enums.TrustCenterNDARequestStatusRequested && auth.IsAnonymousFromContext(ctx) {
				logx.FromContext(ctx).Warn().Str("status", requestedStatus.String()).Msg("nda status attempted to be set from anon context")
				return nil, ErrNDARequestStatusNotAllowed
			}

			recordSigned := requestedStatus == enums.TrustCenterNDARequestStatusSigned

			requestedDocIDs := m.TrustCenterDocsIDs()
			accessLevel, _ := m.AccessLevel()

			if accessLevel == enums.TrustCenterNDARequestAccessLevelLimited && len(requestedDocIDs) == 0 {
				return nil, ErrDocumentsRequired
			}

			if err := checkGrantableDocuments(ctx, m.Client(), trustCenterID, requestedDocIDs); err != nil {
				return nil, err
			}

			if err := checkAgreementTemplate(ctx, m.Client(), trustCenterID, accessLevel, requestedDocIDs); err != nil {
				return nil, err
			}

			email, _ := m.Email()

			queryCtx := ctx
			if auth.IsTrustCenterFromContext(ctx) {
				queryCtx = auth.WithInternalOperationContext(ctx)
			}

			existingRequest, err := m.Client().TrustCenterNDARequest.Query().
				Where(
					trustcenterndarequest.TrustCenterIDEQ(trustCenterID),
					trustcenterndarequest.EmailEqualFold(email),
				).
				Only(queryCtx)
			if err != nil && !generated.IsNotFound(err) {
				return nil, err
			}

			if existingRequest != nil {
				if recordSigned {
					return recordSignedNDARequest(ctx, queryCtx, m, existingRequest)
				}

				return repeatNDARequest(ctx, queryCtx, m, existingRequest)
			}

			companyName, _ := m.CompanyName()
			if auth.IsAnonymousFromContext(ctx) && strings.TrimSpace(companyName) == "" {
				if err := checkCompanyNameOptional(ctx, m.Client(), trustCenterID, email); err != nil {
					return nil, err
				}
			}

			if recordSigned {
				if err := defaultSignedAt(m); err != nil {
					return nil, err
				}
			}

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			request, ok := v.(*generated.TrustCenterNDARequest)
			if !ok {
				return v, nil
			}

			// a request created as already signed grants access directly, there is nothing to
			// request a signature for and nothing to approve
			if recordSigned {
				if err := grantNDASignedAccess(ctx, m, []*generated.TrustCenterNDARequest{request}); err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("failed to grant nda access for created signed request")
					return nil, err
				}

				return v, nil
			}

			return v, nil
		})
	}, ent.OpCreate)
}

// HookTrustCenterNDARequestUpdate handles NDA request status updates
func HookTrustCenterNDARequestUpdate() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.TrustCenterNDARequestFunc(func(ctx context.Context, m *generated.TrustCenterNDARequestMutation) (generated.Value, error) {
			if isDeleteOp(ctx, m) {
				if err := handleNDARequestDelete(ctx, m); err != nil {
					return nil, err
				}

				return next.Mutate(ctx, m)
			}

			status, ok := m.Status()

			// on update one, check if status is set, if not get old status
			if m.Op().Is(ent.OpUpdateOne) && (!ok || status == "") {
				oldStatus, err := m.OldStatus(ctx)

				// if status isn't set on mutation, set to the old status
				if err == nil && status == "" {
					status = oldStatus
				}
			}

			if !ok || (status != enums.TrustCenterNDARequestStatusApproved && status != enums.TrustCenterNDARequestStatusSigned) {
				return next.Mutate(ctx, m)
			}

			if status == enums.TrustCenterNDARequestStatusSigned {
				if err := defaultSignedAt(m); err != nil {
					return nil, err
				}

				// resolve the targets first, the status predicate no longer matches after the update
				requests, err := ndaRequestsFromMutation(ctx, m)
				if err != nil {
					return nil, err
				}

				retVal, err := next.Mutate(ctx, m)
				if err != nil {
					return nil, err
				}

				if err := grantNDASignedAccess(ctx, m, requests); err != nil {
					return nil, err
				}

				return retVal, nil
			}

			// if approved, set the timestamp in the ISO8601 format
			now, err := models.ToDateTime(time.Now().UTC().Format(time.RFC3339))
			if err != nil {
				return nil, err
			}

			m.SetApprovedAt(*now)

			autoApproved, _ := m.AutoApproved()
			if _, ok := m.ApprovedByUserID(); !ok && !autoApproved {
				userID, err := auth.GetSubjectIDFromContext(ctx)
				if err != nil || userID == "" {
					return nil, auth.ErrNoAuthUser
				}

				m.SetApprovedByUserID(userID)
			}

			// resolved before the mutation so the approval of an already signed request can be completed
			requests, err := ndaRequestsFromMutation(ctx, m)
			if err != nil {
				return nil, err
			}

			retVal, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			restored, err := restoreSignedNDAAccess(ctx, m, requests, autoApproved)
			if err != nil {
				return nil, err
			}

			if !autoApproved {
				if err := activateApprovedAccessGrants(ctx, m.Client(), requests); err != nil {
					return nil, err
				}
			}

			if _, ok := retVal.(*generated.TrustCenterNDARequest); ok && len(restored) == 1 {
				return restored[0], nil
			}

			return retVal, nil
		})
	}, ent.OpUpdateOne|ent.OpUpdate|ent.OpDeleteOne|ent.OpDelete)
}

func handleNDARequestDelete(ctx context.Context, m *generated.TrustCenterNDARequestMutation) error {
	requests, err := ndaRequestsFromMutation(ctx, m)
	if err != nil {
		return err
	}

	if len(requests) == 0 {
		return nil
	}

	deleteTuples := make([]fgax.TupleKey, 0, len(requests))
	for _, request := range requests {
		deleteTuples = append(deleteTuples, ndaSignedTuple(request.ID, request.TrustCenterID))
	}

	if _, err := m.Authz.WriteTupleKeys(ctx, nil, deleteTuples); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to delete relationship tuple for deleted NDA request")

		return ErrInternalServerError
	}

	// deleting a request removes the requester's access
	for _, request := range requests {
		if request.AccessGrantID == nil {
			continue
		}

		err := m.Client().AccessGrant.UpdateOneID(*request.AccessGrantID).
			SetStatus(enums.AccessGrantStatusRevoked).
			Exec(ctx)
		if err != nil && !generated.IsNotFound(err) {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to revoke access grant of deleted nda request")

			return err
		}
	}

	return nil
}

// defaultSignedAt stamps the signed timestamp only when the caller did not record one, so a
// backfilled signature keeps its historical date
func defaultSignedAt(m *generated.TrustCenterNDARequestMutation) error {
	if _, ok := m.SignedAt(); ok {
		return nil
	}

	now, err := models.ToDateTime(time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}

	m.SetSignedAt(*now)

	return nil
}

// ndaSignedTuple builds the legacy tuple that gave a signer document access, it is only ever deleted now
func ndaSignedTuple(requestID, trustCenterID string) fgax.TupleKey {
	return fgax.GetTupleKey(fgax.TupleRequest{
		SubjectID:   fmt.Sprintf("%s%s", authmanager.AnonTrustCenterJWTPrefix, requestID),
		SubjectType: "user",
		ObjectID:    trustCenterID,
		ObjectType:  "trust_center",
		Relation:    "nda_signed",
	})
}

// grantNDASignedAccess gives every signed request its access grant
func grantNDASignedAccess(ctx context.Context, m *generated.TrustCenterNDARequestMutation, requests []*generated.TrustCenterNDARequest) error {
	for _, request := range requests {
		signed, err := m.Client().TrustCenterNDARequest.Query().
			Where(trustcenterndarequest.ID(request.ID)).
			WithTrustCenterDocs(func(q *generated.TrustCenterDocQuery) {
				q.Select(trustcenterdoc.FieldID)
			}).
			Only(auth.WithInternalReadContext(ctx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load signed nda request")

			return err
		}

		if err := activateNDAAccessGrant(ctx, m.Client(), signed); err != nil {
			return err
		}
	}

	return nil
}

// activateNDAAccessGrant gives a signed request its access grant; the request must be loaded with its documents
func activateNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) error {
	// a requester who signs before opening the request link is held to the same approval rules
	if request.AccessGrantID == nil && auth.IsTrustCenterFromContext(ctx) {
		if _, err := applyAccessRequest(ctx, client, authmanager.AnonTrustCenterJWTPrefix+request.ID, request.TrustCenterID, request.Email, true); err != nil {
			return err
		}

		grantID, err := client.TrustCenterNDARequest.Query().
			Where(trustcenterndarequest.ID(request.ID)).
			Select(trustcenterndarequest.FieldAccessGrantID).
			String(auth.WithInternalReadContext(ctx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of signed nda request")

			return err
		}

		request.AccessGrantID = &grantID
	}

	if request.AccessGrantID != nil {
		signed, err := signAccessGrant(ctx, client, request)
		if err != nil || signed {
			return err
		}
	}

	scope := enums.AccessGrantScopeAll
	if request.AccessLevel == enums.TrustCenterNDARequestAccessLevelLimited {
		scope = enums.AccessGrantScopeSelected
	}

	grant, err := recordNDAAccessGrant(ctx, client, request, scope)
	if err != nil {
		return err
	}

	return linkNDAAccessGrant(ctx, client, request, grant.ID)
}

// recordNDAAccessGrant creates or updates the requester's access grant from a signed request
func recordNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, scope enums.AccessGrantScope) (*generated.AccessGrant, error) {
	ownerID, err := trustCenterOwnerID(ctx, client, request.TrustCenterID)
	if err != nil {
		return nil, err
	}

	email, err := accessGrantEmail(ctx, request.Email)
	if err != nil {
		return nil, err
	}

	// the signer is anonymous, so the grant is written as the owning organization without its own link email
	grantCtx, err := withoutAccessGrantLink(auth.WithOrgInternalCaller(ctx, ownerID))
	if err != nil {
		return nil, err
	}

	signedAt := ndaRequestSignedAt(request)

	method := ndaRequestApprovalMethod(request)

	// the documents are recorded as approved the way the request was
	grantCtx = contextx.With(grantCtx, AccessGrantDocumentApproval{Method: method, UserID: request.ApprovedByUserID})

	requested := lo.Map(request.Edges.TrustCenterDocs, func(doc *generated.TrustCenterDoc, _ int) string { return doc.ID })

	// documents that stopped being grantable are left out
	docIDs, err := grantableDocumentIDs(ctx, client, request.TrustCenterID, requested)
	if err != nil {
		return nil, err
	}

	grant, err := client.AccessGrant.Query().
		Where(accessgrant.TrustCenterID(request.TrustCenterID), accessgrant.Email(email)).
		Only(grantCtx)

	switch {
	case generated.IsNotFound(err):
		return createNDAAccessGrant(grantCtx, client, request, ownerID, email, signedAt, method, scope, docIDs)
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant for nda request")

		return nil, err
	}

	update := client.AccessGrant.UpdateOne(grant)

	if grant.AgreementSignedAt == nil {
		update.SetAgreementSignedAt(signedAt)
	}

	// the documents are written as rows before the grant is saved, one row for each document
	switch {
	// an active grant is widened, never narrowed
	case grant.Status == enums.AccessGrantStatusActive:
		if scope == enums.AccessGrantScopeAll {
			update.SetScope(scope)
		}

		if err := AddAccessGrantDocuments(grantCtx, client, grant.ID, docIDs); err != nil {
			return nil, err
		}
	// a revoked grant stays revoked unless the request was approved since
	case grant.Status == enums.AccessGrantStatusRevoked && !approvedSinceRevoke(request, grant):
	// otherwise the grant becomes what the request covers
	default:
		update.SetScope(scope).
			SetStatus(enums.AccessGrantStatusActive).
			SetApprovalMethod(method).
			SetNillableGrantedByUserID(request.ApprovedByUserID)

		if request.ApprovedAt != nil {
			update.SetGrantedAt(time.Time(*request.ApprovedAt))
		}

		held, err := client.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grant.ID)).
			Select(accessgrantdocument.FieldTrustCenterDocID).
			Strings(grantCtx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant documents")

			return nil, err
		}

		if err := RemoveAccessGrantDocuments(grantCtx, client, grant.ID, held); err != nil {
			return nil, err
		}

		if err := AddAccessGrantDocuments(grantCtx, client, grant.ID, docIDs); err != nil {
			return nil, err
		}
	}

	grant, err = update.Save(grantCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to update access grant from nda request")

		return nil, err
	}

	return grant, nil
}

// linkNDAAccessGrant records on the request which access grant it led to
func linkNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grantID string) error {
	if request.AccessGrantID != nil && *request.AccessGrantID == grantID {
		return nil
	}

	if err := client.TrustCenterNDARequest.UpdateOneID(request.ID).
		SetAccessGrantID(grantID).
		Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to link nda request to access grant")

		return err
	}

	return nil
}

// accessGrantEmail returns the normalized grant email for a request email
func accessGrantEmail(ctx context.Context, email string) (string, error) {
	address, ok := parseEmail(email)
	if !ok {
		logx.FromContext(ctx).Error().Msg("failed to parse nda request email")

		return "", ErrAccessGrantEmailInvalid
	}

	return strings.ToLower(address), nil
}

// signAccessGrant records the request signature on its grant, false when the grant is gone
func signAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) (bool, error) {
	ownerID, err := trustCenterOwnerID(ctx, client, request.TrustCenterID)
	if err != nil {
		return false, err
	}

	grantCtx, err := withoutAccessGrantLink(auth.WithOrgInternalCaller(ctx, ownerID))
	if err != nil {
		return false, err
	}

	grant, err := client.AccessGrant.Get(grantCtx, *request.AccessGrantID)

	switch {
	case generated.IsNotFound(err):
		return false, nil
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of signed nda request")

		return false, err
	case grant.AgreementSignedAt != nil:
		return true, nil
	}

	update := client.AccessGrant.UpdateOne(grant).SetAgreementSignedAt(ndaRequestSignedAt(request))

	full, err := signedForFullAccess(ctx, client, request, grant)
	if err != nil {
		return false, err
	}

	if full {
		update.SetScope(enums.AccessGrantScopeAll)

		if grant.Status == enums.AccessGrantStatusPending {
			update.SetStatus(enums.AccessGrantStatusActive).SetApprovalMethod(ndaRequestApprovalMethod(request)).SetNillableGrantedByUserID(request.ApprovedByUserID)
		}

		grantCtx = contextx.With(grantCtx, AccessGrantDocumentChange{})
	}

	if err := update.Exec(grantCtx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to record signature on access grant")

		return false, err
	}

	return true, nil
}

// ndaRequestSignedAt is when the request was signed, now when it carries no time
func ndaRequestSignedAt(request *generated.TrustCenterNDARequest) time.Time {
	if request.SignedAt != nil {
		return time.Time(*request.SignedAt)
	}

	return time.Now()
}

// activateApprovedAccessGrants reactivates a revoked grant or approves the waiting documents of unsigned requests a user approved
func activateApprovedAccessGrants(ctx context.Context, client *generated.Client, requests []*generated.TrustCenterNDARequest) error {
	for _, request := range requests {
		if request.AccessGrantID == nil || request.SignedAt != nil {
			continue
		}

		grant, err := client.AccessGrant.Get(ctx, *request.AccessGrantID)

		switch {
		case generated.IsNotFound(err):
			continue
		case err != nil:
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of approved nda request")

			return err
		case grant.Status == enums.AccessGrantStatusRevoked:
			if _, err := activateApprovedAccessGrant(ctx, client, grant.ID); err != nil {
				return err
			}

			continue
		}

		waiting, err := grant.QueryAccessGrantDocuments().
			Where(accessgrantdocument.StatusEQ(enums.AccessGrantStatusPending), accessgrantdocument.ApprovedAtIsNil()).
			Select(accessgrantdocument.FieldTrustCenterDocID).
			Strings(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load waiting documents of approved nda request")

			return err
		}

		if len(waiting) == 0 {
			continue
		}

		// the grant sends its access link once it is active and nothing waits
		if err := grant.Update().Exec(contextx.With(ctx, AccessGrantDocumentChange{Approve: waiting})); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to approve waiting documents of approved nda request")

			return err
		}
	}

	return nil
}

// ndaRequestApprovalMethod is how the requester was approved to sign
func ndaRequestApprovalMethod(request *generated.TrustCenterNDARequest) enums.AccessGrantApprovalMethod {
	if request.AutoApproved || request.ApprovedByUserID == nil {
		return enums.AccessGrantApprovalMethodAutomatic
	}

	return enums.AccessGrantApprovalMethodManual
}

// signedForFullAccess reports whether signing grants all auto approved documents
func signedForFullAccess(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant) (bool, error) {
	if request.AccessLevel != enums.TrustCenterNDARequestAccessLevelFull || grant.Status == enums.AccessGrantStatusRevoked {
		return false, nil
	}

	readCtx := auth.WithInternalReadContext(ctx)

	// a document waiting for a user or declined keeps the grant to its named documents
	held, err := client.AccessGrantDocument.Query().
		Where(
			accessgrantdocument.AccessGrantID(grant.ID),
			accessgrantdocument.Or(accessgrantdocument.ApprovedAtIsNil(), accessgrantdocument.StatusEQ(enums.AccessGrantStatusRevoked)),
			accessgrantdocument.HasTrustCenterDocWith(trustcenterdoc.ApprovalMethodEQ(enums.AccessGrantApprovalMethodAutomatic)),
		).
		Exist(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant for automatically approved documents held for a user")

		return false, err
	}

	if held || request.ApprovedByUserID != nil {
		return !held, nil
	}

	setting, err := client.TrustCenterSetting.Query().
		Where(
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
			trustcentersetting.TrustCenterID(request.TrustCenterID),
		).
		Select(trustcentersetting.FieldAccessApprovalRules).
		Only(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access approval rules of signed nda request")

		return false, err
	}

	return federalAccessApproved(grant, setting.AccessApprovalRules) || !accessRequestExcluded(readCtx, client, setting.AccessApprovalRules, request), nil
}

// requestedDocuments matches the documents a request covers
func requestedDocuments(accessLevel enums.TrustCenterNDARequestAccessLevel, docIDs []string) predicate.TrustCenterDoc {
	named := trustcenterdoc.IDIn(docIDs...)
	if accessLevel != enums.TrustCenterNDARequestAccessLevelFull {
		return named
	}

	return trustcenterdoc.Or(named, trustcenterdoc.ApprovalMethodEQ(enums.AccessGrantApprovalMethodAutomatic))
}

// agreementRequired reports whether a requested document requires a signed agreement
func agreementRequired(ctx context.Context, client *generated.Client, trustCenterID string, accessLevel enums.TrustCenterNDARequestAccessLevel, docIDs []string) (bool, error) {
	required, err := client.TrustCenterDoc.Query().
		Where(
			trustcenterdoc.TrustCenterID(trustCenterID),
			trustcenterdoc.VisibilityEQ(enums.TrustCenterDocumentVisibilityProtected),
			trustcenterdoc.AgreementRequired(true),
			requestedDocuments(accessLevel, docIDs),
		).
		Exist(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check requested documents for a required agreement")

		return false, err
	}

	return required, nil
}

// checkAgreementTemplate rejects documents requiring an agreement when none exists
func checkAgreementTemplate(ctx context.Context, client *generated.Client, trustCenterID string, accessLevel enums.TrustCenterNDARequestAccessLevel, docIDs []string) error {
	required, err := agreementRequired(ctx, client, trustCenterID, accessLevel, docIDs)
	if err != nil || !required {
		return err
	}

	ndaExists, err := client.Template.Query().
		Where(template.KindEQ(enums.TemplateKindTrustCenterNda)).
		Exist(ctx)
	if err != nil {
		return err
	}

	if !ndaExists {
		return ErrNDATemplateRequired
	}

	return nil
}

// checkCompanyNameOptional allows no company only for a FedRAMP access email on an exempting trust center
func checkCompanyNameOptional(ctx context.Context, client *generated.Client, trustCenterID, email string) error {
	if !federaldomains.AccessEmail(email) {
		return ErrCompanyNameRequired
	}

	setting, err := client.TrustCenterSetting.Query().
		Where(
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
			trustcentersetting.TrustCenterID(trustCenterID),
		).
		Select(trustcentersetting.FieldAccessApprovalRules).
		Only(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access approval rules for a request without a company")

		return err
	}

	if !setting.AccessApprovalRules.ApproveFederalDomains {
		return ErrCompanyNameRequired
	}

	return nil
}

// repeatNDARequest adds a repeat request's documents to the existing request
func repeatNDARequest(ctx, queryCtx context.Context, m *generated.TrustCenterNDARequestMutation, existing *generated.TrustCenterNDARequest) (*generated.TrustCenterNDARequest, error) {
	held, err := existing.QueryTrustCenterDocs().IDs(queryCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load documents of repeat nda request")

		return nil, err
	}

	added := lo.Without(m.TrustCenterDocsIDs(), held...)

	accessLevel, _ := m.AccessLevel()
	widened := accessLevel == enums.TrustCenterNDARequestAccessLevelFull && existing.AccessLevel != accessLevel

	if len(added) > 0 || widened {
		update := tx.FromContext(ctx).TrustCenterNDARequest.UpdateOne(existing).AddTrustCenterDocIDs(added...)
		if widened {
			update.SetAccessLevel(accessLevel)
		}

		// added documents are not covered by the earlier approval
		if existing.ApprovedByUserID != nil {
			update.ClearApprovedByUserID()
		}

		existing, err = update.Save(queryCtx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to add documents to repeat nda request")

			return nil, err
		}
	}

	return reopenRevokedNDARequest(ctx, queryCtx, m, existing)
}

// ConvertSignedNDARequest moves a legacy signed request to a full access grant and removes its old tuple
func ConvertSignedNDARequest(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) error {
	grant, err := recordNDAAccessGrant(ctx, client, request, enums.AccessGrantScopeAll)
	if err != nil {
		return err
	}

	if _, err := client.Authz.WriteTupleKeys(ctx, nil, []fgax.TupleKey{ndaSignedTuple(request.ID, request.TrustCenterID)}); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to delete nda_signed relationship tuple")

		return err
	}

	// linked last so a failed tuple delete is retried
	return linkNDAAccessGrant(ctx, client, request, grant.ID)
}

// trustCenterOwnerID returns the organization that owns the trust center
func trustCenterOwnerID(ctx context.Context, client *generated.Client, trustCenterID string) (string, error) {
	ownerID, err := client.TrustCenter.Query().
		Where(trustcenter.ID(trustCenterID)).
		Select(trustcenter.FieldOwnerID).
		String(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load trust center owner")

		return "", err
	}

	return ownerID, nil
}

// createNDAAccessGrant creates the active access grant of a signed NDA request
func createNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, ownerID, email string, signedAt time.Time, method enums.AccessGrantApprovalMethod, scope enums.AccessGrantScope, docIDs []string) (*generated.AccessGrant, error) {
	create := client.AccessGrant.Create().
		SetOwnerID(ownerID).
		SetTrustCenterID(request.TrustCenterID).
		SetEmail(email).
		SetName(strings.TrimSpace(request.FirstName + " " + request.LastName)).
		SetNillableCompanyName(request.CompanyName).
		SetScope(scope).
		SetAgreementSignedAt(signedAt).
		SetStatus(enums.AccessGrantStatusActive).
		SetApprovalMethod(method).
		SetNillableGrantedByUserID(request.ApprovedByUserID)

	if request.ApprovedAt != nil {
		create.SetGrantedAt(time.Time(*request.ApprovedAt))
	}

	grant, err := create.Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to create access grant from nda request")

		return nil, err
	}

	// the documents are written as rows once the grant exists, one row for each document
	if err := AddAccessGrantDocuments(ctx, client, grant.ID, docIDs); err != nil {
		return nil, err
	}

	return grant, nil
}

// reopenRevokedNDARequest sends a repeat request back for approval when the requester's access grant was revoked or deleted
func reopenRevokedNDARequest(ctx, queryCtx context.Context, m *generated.TrustCenterNDARequestMutation, existing *generated.TrustCenterNDARequest) (*generated.TrustCenterNDARequest, error) {
	if existing.Status != enums.TrustCenterNDARequestStatusSigned || existing.AccessGrantID == nil {
		return existing, nil
	}

	ownerID, err := trustCenterOwnerID(ctx, m.Client(), existing.TrustCenterID)
	if err != nil {
		return nil, err
	}

	// the requester is anonymous and cannot read grants
	held, err := m.Client().AccessGrant.Query().
		Where(accessgrant.ID(*existing.AccessGrantID), accessgrant.StatusNEQ(enums.AccessGrantStatusRevoked)).
		Exist(utils.WithOrgInternalReadCaller(ctx, ownerID))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant of repeat nda request")

		return nil, err
	}

	if held {
		return existing, nil
	}

	reopened, err := tx.FromContext(ctx).TrustCenterNDARequest.UpdateOne(existing).
		SetStatus(enums.TrustCenterNDARequestStatusNeedsApproval).
		Save(queryCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to return nda request for approval")

		return nil, err
	}

	return reopened, nil
}

// restoreSignedNDAAccess approves the access grant of already signed requests again and returns them to signed
func restoreSignedNDAAccess(ctx context.Context, m *generated.TrustCenterNDARequestMutation, requests []*generated.TrustCenterNDARequest, autoApproved bool) ([]*generated.TrustCenterNDARequest, error) {
	var restored []*generated.TrustCenterNDARequest

	for _, request := range requests {
		if request.AccessGrantID == nil || request.SignedAt == nil {
			continue
		}

		approve := m.Client().AccessGrant.UpdateOneID(*request.AccessGrantID).SetStatus(enums.AccessGrantStatusActive)
		if autoApproved {
			approve.SetApprovalMethod(enums.AccessGrantApprovalMethodAutomatic)
		}

		// the signed request notifies the requester, so the grant does not send its own link
		grantCtx, err := withoutAccessGrantLink(ctx)
		if err != nil {
			return nil, err
		}

		// a deleted grant is replaced when the request returns to signed below
		if err := approve.Exec(grantCtx); err != nil && !generated.IsNotFound(err) {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to approve access grant of signed nda request")

			return nil, err
		}

		signed, err := m.Client().TrustCenterNDARequest.UpdateOneID(request.ID).
			SetStatus(enums.TrustCenterNDARequestStatusSigned).
			SetSignedAt(*request.SignedAt).
			Save(auth.WithInternalOperationContext(ctx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to return nda request to signed")

			return nil, err
		}

		restored = append(restored, signed)
	}

	return restored, nil
}

// ndaRequestsFromMutation loads the id, trust center id, access grant id and signed time of every request the mutation targets
func ndaRequestsFromMutation(ctx context.Context, m *generated.TrustCenterNDARequestMutation) ([]*generated.TrustCenterNDARequest, error) {
	var ids []string

	switch m.Op() {
	case ent.OpDelete, ent.OpUpdate:
		var err error

		ids, err = m.IDs(ctx)
		if err != nil {
			return nil, err
		}
	case ent.OpDeleteOne, ent.OpUpdateOne:
		id, ok := m.ID()
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrInvalidInput, "id is required")
		}

		ids = []string{id}
	}

	if len(ids) == 0 {
		return nil, nil
	}

	return m.Client().TrustCenterNDARequest.Query().
		Where(trustcenterndarequest.IDIn(ids...)).
		Select(trustcenterndarequest.FieldID, trustcenterndarequest.FieldTrustCenterID, trustcenterndarequest.FieldAccessGrantID, trustcenterndarequest.FieldSignedAt).
		All(auth.WithInternalReadContext(ctx))
}

// recordSignedNDARequest marks an existing request signed when an already signed NDA is recorded
// for an email that has requested access before
func recordSignedNDARequest(ctx, queryCtx context.Context, m *generated.TrustCenterNDARequestMutation, existing *generated.TrustCenterNDARequest) (*generated.TrustCenterNDARequest, error) {
	if existing.Status == enums.TrustCenterNDARequestStatusSigned {
		return existing, nil
	}

	update := tx.FromContext(ctx).TrustCenterNDARequest.UpdateOne(existing).
		SetStatus(enums.TrustCenterNDARequestStatusSigned)

	if signedAt, ok := m.SignedAt(); ok {
		update.SetSignedAt(signedAt)
	}

	if fileID, ok := m.FileID(); ok {
		update.SetFileID(fileID)
	}

	if documentDataID, ok := m.DocumentDataID(); ok {
		update.SetDocumentDataID(documentDataID)
	}

	return update.Save(queryCtx)
}

// ndaApproverRoles are the fallback organization roles notified when no NDA approver group is configured.
var ndaApproverRoles = []enums.Role{enums.RoleOwner, enums.RoleSuperAdmin, enums.RoleAdmin}

func sendNDAApprovalRequestEmails(ctx context.Context, client *generated.Client, ndaRequest *generated.TrustCenterNDARequest, ownerID string, approverGroupID *string) error {
	internalCtx := auth.WithInternalReadContext(ctx)

	org, err := client.Organization.Query().
		Where(organization.IDEQ(ownerID)).
		Select(organization.FieldDisplayName).
		Only(internalCtx)
	if err != nil {
		return err
	}

	emails, err := getNDAApproverEmails(ctx, client, ownerID, approverGroupID)
	if err != nil {
		return err
	}
	if len(emails) == 0 {
		return nil
	}

	requesterName := fmt.Sprintf("%s %s", ndaRequest.FirstName, ndaRequest.LastName)
	if requesterName == " " {
		requesterName = ""
	}

	err = sendSystemEmail(ctx, emaildef.TCNDAApprovalRequestOp.Name(), emaildef.TrustCenterNDAApprovalRequestEmail{
		Email: emails[0], Recipients: emails,
		OrgName:        org.DisplayName,
		OrgID:          ownerID,
		RequesterName:  requesterName,
		RequesterEmail: ndaRequest.Email,
	})
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("could not send email to organization approvers")
	}

	return nil
}

func getNDAApproverEmails(ctx context.Context, client *generated.Client, ownerID string, approverGroupID *string) ([]string, error) {
	ids, err := getNDAApproverUserIDs(ctx, client, ownerID, approverGroupID)
	if err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return nil, nil
	}

	internalCtx := auth.WithInternalReadContext(ctx)

	var emails []string

	err = client.User.Query().
		Where(user.IDIn(ids...)).
		Select(user.FieldEmail).
		Scan(internalCtx, &emails)
	if err != nil {
		return nil, err
	}

	return lo.Uniq(lo.Filter(emails, func(email string, _ int) bool {
		return email != ""
	})), nil
}

func getNDAApproverUserIDs(ctx context.Context, client *generated.Client, ownerID string, approverGroupID *string) ([]string, error) {
	// approvers are read for the trust center owner org regardless of who made the request, both queries are pinned to it
	internalCtx := auth.WithInternalReadCrossOrgContext(ctx)

	if approverGroupID != nil && *approverGroupID != "" {
		var ids []string

		err := client.GroupMembership.Query().
			Where(groupmembership.GroupID(*approverGroupID)).
			Select(groupmembership.FieldUserID).
			Scan(internalCtx, &ids)
		if err != nil {
			return nil, err
		}

		return lo.Uniq(ids), nil
	}

	var ids []string

	err := client.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(ownerID),
			orgmembership.RoleIn(ndaApproverRoles...),
		).
		Select(orgmembership.FieldUserID).
		Scan(internalCtx, &ids)
	if err != nil {
		return nil, err
	}

	return lo.Uniq(ids), nil
}
