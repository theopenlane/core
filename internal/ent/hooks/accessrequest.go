package hooks

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/contextx"
	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
)

// AccessRequestState is what a confirmed access request waits for
type AccessRequestState struct {
	// SignatureRequired reports requested documents wait for the agreement
	SignatureRequired bool
	// AwaitingApproval reports a user must approve the requester or a document
	AwaitingApproval bool
	// AccessGranted reports the requester's grant gives access
	AccessGranted bool
}

// ConfirmAccessRequest confirms the email of an access request link and applies its documents
func ConfirmAccessRequest(ctx context.Context, client *generated.Client, subjectID, trustCenterID, email string) (*AccessRequestState, error) {
	return applyAccessRequest(ctx, client, subjectID, trustCenterID, email, true)
}

// applyAccessRequest applies the documents of an access request to the requester's grant, emailVerified reports the requester opened a link sent to the email
func applyAccessRequest(ctx context.Context, client *generated.Client, subjectID, trustCenterID, email string, emailVerified bool) (*AccessRequestState, error) {
	linked, ok := accessRequestOfSubject(subjectID)
	if !ok {
		return nil, ErrAccessRequestLinkRequired
	}

	ownerID, err := trustCenterOwnerID(ctx, client, trustCenterID)
	if err != nil {
		return nil, err
	}

	readCtx := utils.WithOrgInternalReadCaller(ctx, ownerID)

	request, err := client.TrustCenterNDARequest.Query().
		Where(
			linked,
			trustcenterndarequest.TrustCenterID(trustCenterID),
			trustcenterndarequest.EmailEqualFold(email),
		).
		WithTrustCenterDocs(func(q *generated.TrustCenterDocQuery) {
			q.Select(trustcenterdoc.FieldID)
		}).
		Only(readCtx)

	switch {
	case generated.IsNotFound(err):
		return nil, ErrAccessRequestLinkRequired
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access request to confirm")

		return nil, err
	case request.Status == enums.TrustCenterNDARequestStatusDeclined:
		return &AccessRequestState{}, nil
	}

	setting, err := client.TrustCenterSetting.Query().
		Where(
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
			trustcentersetting.TrustCenterID(trustCenterID),
		).
		Only(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load trust center setting to confirm access request")

		return nil, err
	}

	writeCtx := auth.WithOrgInternalCaller(ctx, ownerID)

	grant, err := confirmedAccessGrant(writeCtx, client, request, ownerID, emailVerified)
	if err != nil {
		return nil, err
	}

	// link before adding documents so the grant waits for the signature
	if err := linkNDAAccessGrant(ctx, client, request, grant.ID); err != nil {
		return nil, err
	}

	if request.ApprovedByUserID != nil {
		// documents are recorded as approved by the user who approved the request
		writeCtx = contextx.With(writeCtx, AccessGrantDocumentApproval{Method: enums.AccessGrantApprovalMethodManual, UserID: request.ApprovedByUserID})

		if grant.Status == enums.AccessGrantStatusRevoked && approvedSinceRevoke(request, grant) {
			grant, err = activateApprovedAccessGrant(writeCtx, client, grant.ID)
			if err != nil {
				return nil, err
			}
		}
	}

	change, err := requestedDocumentChange(readCtx, client, request, grant, setting.AccessApprovalRules)
	if err != nil {
		return nil, err
	}

	if len(change.Request) > 0 {
		if err := client.AccessGrant.UpdateOne(grant).AddTrustCenterDocIDs(change.Request...).Exec(contextx.With(writeCtx, change)); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to add requested documents to access grant")

			return nil, err
		}
	}

	grant, err = client.AccessGrant.Get(readCtx, grant.ID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of confirmed access request")

		return nil, err
	}

	pending := accessgrantdocument.And(
		accessgrantdocument.AccessGrantID(grant.ID),
		accessgrantdocument.StatusEQ(enums.AccessGrantStatusPending),
	)

	awaitingUser, err := client.AccessGrantDocument.Query().
		Where(pending, accessgrantdocument.ApprovedAtIsNil()).
		Exist(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant documents waiting for a user")

		return nil, err
	}

	federal := federalAccessApproved(grant, setting.AccessApprovalRules)
	agreementNeeded := false

	if grant.AgreementSignedAt == nil && !federal {
		agreementNeeded, err = client.AccessGrantDocument.Query().
			Where(pending, accessgrantdocument.HasTrustCenterDocWith(trustcenterdoc.AgreementRequired(true))).
			Exist(readCtx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant documents waiting for a signature")

			return nil, err
		}
	}

	named, err := client.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grant.ID)).
		Exist(readCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant for documents")

		return nil, err
	}

	if agreementNeeded || !named || federal {
		request, err = settleNDARequestApproval(writeCtx, client, request, setting, federal && grant.Status != enums.AccessGrantStatusRevoked)
		if err != nil {
			return nil, err
		}
	}

	notifyConfirmedAccessRequest(writeCtx, client, request, grant, setting, change, awaitingUser)

	return &AccessRequestState{
		SignatureRequired: agreementNeeded && request.Status == enums.TrustCenterNDARequestStatusApproved,
		AwaitingApproval:  awaitingUser || request.Status == enums.TrustCenterNDARequestStatusNeedsApproval,
		AccessGranted:     grant.Status == enums.AccessGrantStatusActive,
	}, nil
}

// accessRequestOfSubject matches the access request a link was sent for
func accessRequestOfSubject(subjectID string) (predicate.TrustCenterNDARequest, bool) {
	if requestID, ok := strings.CutPrefix(subjectID, authmanager.AnonTrustCenterJWTPrefix); ok {
		return trustcenterndarequest.ID(requestID), true
	}

	if grantID, ok := strings.CutPrefix(subjectID, authmanager.AnonAccessGrantJWTPrefix); ok {
		return trustcenterndarequest.AccessGrantID(grantID), true
	}

	return nil, false
}

// confirmedAccessGrant returns the requester's grant, created pending when missing
func confirmedAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, ownerID string, emailVerified bool) (*generated.AccessGrant, error) {
	email, err := accessGrantEmail(ctx, request.Email)
	if err != nil {
		return nil, err
	}

	grant, err := client.AccessGrant.Query().
		Where(accessgrant.TrustCenterID(request.TrustCenterID), accessgrant.Email(email)).
		Only(ctx)

	switch {
	case generated.IsNotFound(err):
		grant, err = client.AccessGrant.Create().
			SetOwnerID(ownerID).
			SetTrustCenterID(request.TrustCenterID).
			SetEmail(email).
			SetName(strings.TrimSpace(request.FirstName + " " + request.LastName)).
			SetNillableCompanyName(request.CompanyName).
			SetScope(enums.AccessGrantScopeSelected).
			SetNillableEmailVerifiedAt(lo.Ternary(emailVerified, lo.ToPtr(time.Now()), nil)).
			Save(ctx)
	case err == nil && emailVerified && grant.EmailVerifiedAt == nil:
		grant, err = client.AccessGrant.UpdateOne(grant).SetEmailVerifiedAt(time.Now()).Save(ctx)
	}

	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to confirm access grant of access request")

		return nil, err
	}

	return grant, nil
}

// requestedDocumentChange returns the documents a request adds to its grant
func requestedDocumentChange(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, rules models.TrustCenterNDARequestSetting) (AccessGrantDocumentChange, error) {
	named := lo.Map(request.Edges.TrustCenterDocs, func(doc *generated.TrustCenterDoc, _ int) string { return doc.ID })

	docs, err := client.TrustCenterDoc.Query().
		Where(
			trustcenterdoc.TrustCenterID(request.TrustCenterID),
			trustcenterdoc.VisibilityEQ(enums.TrustCenterDocumentVisibilityProtected),
			requestedDocuments(request.AccessLevel, named),
		).
		Select(trustcenterdoc.FieldID, trustcenterdoc.FieldApprovalMethod).
		All(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load requested trust center documents")

		return AccessGrantDocumentChange{}, err
	}

	held, err := client.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grant.ID)).
		Select(accessgrantdocument.FieldTrustCenterDocID).
		Strings(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load documents of access grant")

		return AccessGrantDocumentChange{}, err
	}

	// a user who approved the request approved its documents
	approved := federalAccessApproved(grant, rules) || request.ApprovedByUserID != nil

	var change AccessGrantDocumentChange

	var automatic []string

	for _, doc := range docs {
		// a document already on the grant keeps its decision
		if lo.Contains(held, doc.ID) {
			continue
		}

		change.Request = append(change.Request, doc.ID)

		if approved || doc.ApprovalMethod == enums.AccessGrantApprovalMethodAutomatic {
			automatic = append(automatic, doc.ID)
		}
	}

	switch {
	case len(automatic) == 0 || grant.Status == enums.AccessGrantStatusRevoked:
	case approved || !accessRequestExcluded(ctx, client, rules, request):
		change.Approve = automatic
	case !rules.ManualApprovalOnFailure:
		change.Decline = automatic
	}

	return change, nil
}

// approvedSinceRevoke reports whether the request was approved after its grant was revoked
func approvedSinceRevoke(request *generated.TrustCenterNDARequest, grant *generated.AccessGrant) bool {
	// approved_at has whole second precision
	return request.ApprovedAt != nil && grant.RevokedAt != nil && time.Time(*request.ApprovedAt).After(*grant.RevokedAt)
}

// activateApprovedAccessGrant activates the grant of a request a user approved
func activateApprovedAccessGrant(ctx context.Context, client *generated.Client, grantID string) (*generated.AccessGrant, error) {
	grant, err := client.AccessGrant.UpdateOneID(grantID).SetStatus(enums.AccessGrantStatusActive).Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to activate access grant of approved access request")

		return nil, err
	}

	return grant, nil
}

// accessRequestExcluded reports whether approval rules exclude the requester from auto approval
func accessRequestExcluded(ctx context.Context, client *generated.Client, rules models.TrustCenterNDARequestSetting, request *generated.TrustCenterNDARequest) bool {
	if approved, matched := validateDomainList(ssoutils.EmailDomain(request.Email), rules); matched {
		return !approved
	}

	if client.EmailVerifier == nil {
		return false
	}

	return validateEmailRules(ctx, client, rules, request)
}

// settleNDARequestApproval sets the nda approval status of a confirmed request
func settleNDARequestApproval(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, setting *generated.TrustCenterSetting, federal bool) (*generated.TrustCenterNDARequest, error) {
	undecided := request.Status == enums.TrustCenterNDARequestStatusRequested ||
		(request.Status == enums.TrustCenterNDARequestStatusApproved && request.ApprovedByUserID == nil && request.SignedAt == nil)
	if !undecided {
		return request, nil
	}

	status, autoApproved := enums.TrustCenterNDARequestStatusApproved, true

	var err error

	if !federal {
		status, autoApproved, err = ndaApprovalStatus(ctx, client, request, setting)
		if err != nil {
			return nil, err
		}
	}

	if status == request.Status {
		return request, nil
	}

	if status == enums.TrustCenterNDARequestStatusApproved {
		ctx, err = withoutNDAApprovalNotification(ctx)
		if err != nil {
			return nil, err
		}
	}

	updated, err := client.TrustCenterNDARequest.UpdateOneID(request.ID).
		Where(trustcenterndarequest.StatusEQ(request.Status)).
		SetStatus(status).
		SetAutoApproved(autoApproved).
		ClearApprovedByUserID().
		Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to record approval of confirmed access request")

		return nil, err
	}

	return updated, nil
}

// notifyConfirmedAccessRequest notifies approvers and the requester, logging failures
func notifyConfirmedAccessRequest(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, setting *generated.TrustCenterSetting, change AccessGrantDocumentChange, awaitingUser bool) {
	if awaitingUser && len(change.Request) > len(change.Approve)+len(change.Decline) {
		approverGroupID := lo.CoalesceOrEmpty(setting.AccessApproverGroupID, setting.NdaApproverGroupID)

		if err := notifyAccessGrantApprovers(ctx, client, request, grant, approverGroupID); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to notify approvers of requested documents")
		}
	}

	if grant.Status != enums.AccessGrantStatusActive || len(change.Approve) == 0 {
		return
	}

	gained, err := client.AccessGrantDocument.Query().
		Where(
			accessgrantdocument.AccessGrantID(grant.ID),
			accessgrantdocument.TrustCenterDocIDIn(change.Approve...),
			accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive),
		).
		Exist(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check documents gained by access grant")

		return
	}

	if !gained {
		return
	}

	released, err := accessGrantDocumentsReleased(ctx, client, grant.ID)
	if err != nil || !released {
		return
	}

	if err := SendAccessGrantLink(ctx, grant); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to send access grant link")
	}
}

// notifyAccessGrantApprovers notifies approvers at most once per cooldown
func notifyAccessGrantApprovers(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, approverGroupID *string) error {
	rt := intruntime.Default()
	if rt == nil {
		return nil
	}

	allowed, err := rt.AllowN(ctx, accessGrantApprovalKeyPrefix+grant.ID, 1, 1, ndaNotificationCooldown)
	if err != nil || !allowed {
		return err
	}

	ctx = auth.ActiveTrustCenterIDKey.Set(ctx, "")

	if err := createNDARequestMutationNotification(ctx, client, request, grant.OwnerID, ulids.New().String()); err != nil {
		return err
	}

	return sendNDAApprovalRequestEmails(ctx, client, request, grant.OwnerID, approverGroupID)
}

// UpdateAccessGrantDocuments approves or declines grant documents as the caller
func UpdateAccessGrantDocuments(ctx context.Context, client *generated.Client, grant *generated.AccessGrant, change AccessGrantDocumentChange) (*generated.AccessGrant, error) {
	docIDs := lo.Uniq(slices.Concat(change.Approve, change.Decline))

	named, err := grant.QueryAccessGrantDocuments().
		Where(accessgrantdocument.TrustCenterDocIDIn(docIDs...)).
		Count(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to count access grant documents to decide")

		return nil, err
	}

	if named != len(docIDs) {
		return nil, ErrAccessGrantDocumentNotFound
	}

	active := accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive)

	before, err := grant.QueryAccessGrantDocuments().Where(active).Count(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to count active access grant documents")

		return nil, err
	}

	releasedBefore, err := accessGrantDocumentsReleased(ctx, client, grant.ID)
	if err != nil {
		return nil, err
	}

	if err := grant.Update().Exec(contextx.With(ctx, change)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to decide access grant documents")

		return nil, err
	}

	grant, err = client.AccessGrant.Get(ctx, grant.ID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load decided access grant")

		return nil, err
	}

	after, err := grant.QueryAccessGrantDocuments().Where(active).Count(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to count active access grant documents")

		return nil, err
	}

	released, err := accessGrantDocumentsReleased(ctx, client, grant.ID)
	if err != nil {
		return nil, err
	}

	// the link is sent once, when the last waiting document is decided or a settled grant gains a document
	if grant.Status == enums.AccessGrantStatusActive && released && after > 0 && (after > before || !releasedBefore) {
		if err := SendAccessGrantLink(ctx, grant); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to send access grant link")
		}
	}

	return grant, nil
}
