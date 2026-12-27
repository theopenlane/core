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

const (
	// accessGrantApprovalKeyPrefix scopes the cooldown of the approver notification to one grant
	accessGrantApprovalKeyPrefix = "accessgrant:approval:"
)

// AccessRequestState is what a confirmed access request still waits for
type AccessRequestState struct {
	// SignatureRequired reports that requested documents wait for the agreement, which the requester can sign now
	SignatureRequired bool
	// AwaitingApproval reports that the requester or a requested document waits for a user to approve it
	AwaitingApproval bool
	// AccessGranted reports that the access grant of the requester gives access
	AccessGranted bool
}

// ConfirmAccessRequest records that the holder of a link sent for an access request controls its email address,
// moves the requested documents onto the access grant of that address and approves the ones that need no user.
// The subject is the one the link carries, of the request or of the access grant the request led to
func ConfirmAccessRequest(ctx context.Context, client *generated.Client, subjectID, trustCenterID, email string) (*AccessRequestState, error) {
	linked, ok := accessRequestOfSubject(subjectID)
	if !ok {
		return nil, ErrAccessRequestLinkRequired
	}

	ownerID, err := trustCenterOwnerID(ctx, client, trustCenterID)
	if err != nil {
		return nil, err
	}

	// the requester is anonymous and cannot read requests, grants or settings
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

	// the grant is written as the owning organization
	writeCtx := auth.WithOrgInternalCaller(ctx, ownerID)

	grant, err := confirmedAccessGrant(writeCtx, client, request, ownerID)
	if err != nil {
		return nil, err
	}

	// linked before the documents are added, a grant an access request led to waits for the signature
	if err := linkNDAAccessGrant(ctx, client, request, grant.ID); err != nil {
		return nil, err
	}

	change, added, err := requestedDocumentChange(readCtx, client, request, grant, setting.AccessApprovalRules)
	if err != nil {
		return nil, err
	}

	if len(change.Request) > 0 {
		if err := client.AccessGrant.UpdateOne(grant).AddTrustCenterDocIDs(added...).Exec(contextx.With(writeCtx, change)); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to add requested documents to access grant")

			return nil, err
		}
	}

	// the grant is read again, its first active document activates it after the update returns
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

	agreementNeeded := false

	if grant.AgreementSignedAt == nil && !federalAccessApproved(grant, setting.AccessApprovalRules) {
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

	// documents that need no agreement leave the request as it is, approving it would let its requester sign
	// without the approval the nda settings ask for. A request that led to no document can still be signed
	if agreementNeeded || !named {
		request, err = settleNDARequestApproval(writeCtx, client, request, setting)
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

// accessRequestOfSubject matches the access request a link was sent for; a link sent after the request was
// signed is presented as a credential of the access grant the request led to
func accessRequestOfSubject(subjectID string) (predicate.TrustCenterNDARequest, bool) {
	if requestID, ok := strings.CutPrefix(subjectID, authmanager.AnonTrustCenterJWTPrefix); ok {
		return trustcenterndarequest.ID(requestID), true
	}

	if grantID, ok := strings.CutPrefix(subjectID, authmanager.AnonAccessGrantJWTPrefix); ok {
		return trustcenterndarequest.AccessGrantID(grantID), true
	}

	return nil, false
}

// confirmedAccessGrant returns the access grant of the requester, created pending when the address has none,
// with the time the address was first confirmed
func confirmedAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, ownerID string) (*generated.AccessGrant, error) {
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
			SetEmailVerifiedAt(time.Now()).
			Save(ctx)
	case err == nil && grant.EmailVerifiedAt == nil:
		grant, err = client.AccessGrant.UpdateOne(grant).SetEmailVerifiedAt(time.Now()).Save(ctx)
	}

	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to confirm access grant of access request")

		return nil, err
	}

	return grant, nil
}

// requestedDocumentChange returns what a confirmed request asks of its access grant and the documents the
// grant does not name yet. A document the grant gives access to or still waits on is left as it is
func requestedDocumentChange(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, rules models.TrustCenterNDARequestSetting) (AccessGrantDocumentChange, []string, error) {
	named := lo.Map(request.Edges.TrustCenterDocs, func(doc *generated.TrustCenterDoc, _ int) string { return doc.ID })

	// documents that stopped being grantable are left out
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

		return AccessGrantDocumentChange{}, nil, err
	}

	rows, err := client.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grant.ID)).
		All(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load documents of access grant")

		return AccessGrantDocumentChange{}, nil, err
	}

	held := lo.KeyBy(rows, func(row *generated.AccessGrantDocument) string { return row.TrustCenterDocID })

	// a federal agency needs no user for any document, whatever its approval method
	federal := federalAccessApproved(grant, rules)

	var change AccessGrantDocumentChange

	var added, automatic []string

	for _, doc := range docs {
		row, onGrant := held[doc.ID]
		if onGrant && row.Status != enums.AccessGrantStatusRevoked {
			continue
		}

		change.Request = append(change.Request, doc.ID)

		if !onGrant {
			added = append(added, doc.ID)
		}

		// a document a user revoked waits for a user again
		if (federal || doc.ApprovalMethod == enums.AccessGrantApprovalMethodAutomatic) && (!onGrant || row.RevokedByUserID == nil) {
			automatic = append(automatic, doc.ID)
		}
	}

	switch {
	// a revoked person waits for a user as well
	case len(automatic) == 0 || grant.Status == enums.AccessGrantStatusRevoked:
	case federal || !accessRequestExcluded(ctx, client, rules, request):
		change.Approve = automatic
	case !rules.ManualApprovalOnFailure:
		change.Decline = automatic
	}

	return change, added, nil
}

// accessRequestExcluded reports whether the access approval rules keep the requester from automatic approval
func accessRequestExcluded(ctx context.Context, client *generated.Client, rules models.TrustCenterNDARequestSetting, request *generated.TrustCenterNDARequest) bool {
	if approved, matched := validateDomainList(ssoutils.EmailDomain(request.Email), rules); matched {
		return !approved
	}

	// without a verifier nothing is known about the address
	if client.EmailVerifier == nil {
		return false
	}

	return validateEmailRules(ctx, client, rules, request)
}

// settleNDARequestApproval moves a confirmed request no user has approved to the status the nda approval
// settings decide, its requester signs the agreement from there
func settleNDARequestApproval(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, setting *generated.TrustCenterSetting) (*generated.TrustCenterNDARequest, error) {
	undecided := request.Status == enums.TrustCenterNDARequestStatusRequested ||
		(request.Status == enums.TrustCenterNDARequestStatusApproved && request.ApprovedByUserID == nil && request.SignedAt == nil)
	if !undecided {
		return request, nil
	}

	status, autoApproved, err := ndaApprovalStatus(ctx, client, request, setting)
	if err != nil {
		return nil, err
	}

	if status == request.Status {
		return request, nil
	}

	// the requester continues on the page the link opened, only approvers are notified of the change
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

// notifyConfirmedAccessRequest tells approvers about newly requested documents that wait for them, and sends
// the requester their link when an active grant gained documents. Failures are logged, the request is confirmed
func notifyConfirmedAccessRequest(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, setting *generated.TrustCenterSetting, change AccessGrantDocumentChange, awaitingUser bool) {
	if awaitingUser && len(change.Request) > len(change.Approve)+len(change.Decline) {
		approverGroupID := lo.CoalesceOrEmpty(setting.AccessApproverGroupID, setting.NdaApproverGroupID)

		if err := notifyAccessGrantApprovers(ctx, client, request, grant, approverGroupID); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to notify approvers of requested documents")
		}
	}

	// a grant that becomes active sends its own link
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

	if err := SendAccessGrantLink(ctx, grant); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to send access grant link")
	}
}

// notifyAccessGrantApprovers notifies the approvers that documents of the grant wait for them, at most once per cooldown
func notifyAccessGrantApprovers(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, grant *generated.AccessGrant, approverGroupID *string) error {
	rt := intruntime.Default()
	if rt == nil {
		return nil
	}

	allowed, err := rt.AllowN(ctx, accessGrantApprovalKeyPrefix+grant.ID, 1, 1, ndaNotificationCooldown)
	if err != nil || !allowed {
		return err
	}

	// notifications belong to the organization, not to the trust center the requester came through
	ctx = auth.ActiveTrustCenterIDKey.Set(ctx, "")

	if err := createNDARequestMutationNotification(ctx, client, request, grant.OwnerID, ulids.New().String()); err != nil {
		return err
	}

	return sendNDAApprovalRequestEmails(ctx, client, request, grant.OwnerID, approverGroupID)
}

// UpdateAccessGrantDocuments approves or declines documents the access grant names as the caller, and sends
// the grantee their link when an active grant gained documents
func UpdateAccessGrantDocuments(ctx context.Context, client *generated.Client, grant *generated.AccessGrant, change AccessGrantDocumentChange) (*generated.AccessGrant, error) {
	docIDs := lo.Uniq(slices.Concat(change.Approve, change.Decline))

	named, err := grant.QueryAccessGrantDocuments().
		Where(accessgrantdocument.TrustCenterDocIDIn(docIDs...)).
		Count(ctx)
	if err != nil {
		return nil, err
	}

	if named != len(docIDs) {
		return nil, ErrAccessGrantDocumentNotFound
	}

	active := accessgrantdocument.StatusEQ(enums.AccessGrantStatusActive)

	before, err := grant.QueryAccessGrantDocuments().Where(active).Count(ctx)
	if err != nil {
		return nil, err
	}

	// the grant is updated so the caller needs edit access to it, and its tuples follow the documents
	if err := grant.Update().Exec(contextx.With(ctx, change)); err != nil {
		return nil, err
	}

	// the grant is read again, its first active document activates it after the update returns
	grant, err = client.AccessGrant.Get(ctx, grant.ID)
	if err != nil {
		return nil, err
	}

	after, err := grant.QueryAccessGrantDocuments().Where(active).Count(ctx)
	if err != nil {
		return nil, err
	}

	if grant.Status == enums.AccessGrantStatusActive && after > before {
		if err := SendAccessGrantLink(ctx, grant); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to send access grant link")
		}
	}

	return grant, nil
}
