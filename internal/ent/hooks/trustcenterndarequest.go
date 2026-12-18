package hooks

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/groupmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/template"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/tx"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/logx"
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

			ndaExists, err := m.Client().Template.Query().
				Where(template.KindEQ(enums.TemplateKindTrustCenterNda)).
				Exist(ctx)
			if err != nil {
				return nil, err
			}

			if !ndaExists {
				return nil, ErrNDATemplateRequired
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

				return reopenRevokedNDARequest(ctx, queryCtx, m, existingRequest)
			}

			// the documents a request names become the documents of its access grant, so they are
			// checked against the trust center here and anonymous requesters cannot name any others
			requestedDocIDs := m.TrustCenterDocsIDs()

			if accessLevel, _ := m.AccessLevel(); accessLevel == enums.TrustCenterNDARequestAccessLevelLimited && len(requestedDocIDs) == 0 {
				return nil, ErrDocumentsRequired
			}

			if err := checkGrantableDocuments(ctx, m.Client(), trustCenterID, requestedDocIDs); err != nil {
				return nil, err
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

			// resolve the targets first, the approval of a request that was already signed is completed below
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

	// deleting a request has always removed the requester's access, so the grant it produced is revoked
	for _, request := range requests {
		if request.AccessGrantID == nil {
			continue
		}

		err := m.Client().AccessGrant.UpdateOneID(*request.AccessGrantID).
			SetStatus(enums.AccessGrantStatusRevoked).
			Exec(ctx)
		if err != nil && !generated.IsNotFound(err) {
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

// ndaSignedTuple builds the tuple that gave trust center document access to the signer of an NDA
// request before access grants existed; it is no longer written and is only deleted, when a request
// is deleted or converted to an access grant
func ndaSignedTuple(requestID, trustCenterID string) fgax.TupleKey {
	return fgax.GetTupleKey(fgax.TupleRequest{
		SubjectID:   fmt.Sprintf("%s%s", authmanager.AnonTrustCenterJWTPrefix, requestID),
		SubjectType: "user",
		ObjectID:    trustCenterID,
		ObjectType:  "trust_center",
		Relation:    "nda_signed",
	})
}

// grantNDASignedAccess gives every signed request its access grant, the grant and not the request drives permissions
func grantNDASignedAccess(ctx context.Context, m *generated.TrustCenterNDARequestMutation, requests []*generated.TrustCenterNDARequest) error {
	for _, request := range requests {
		signed, err := m.Client().TrustCenterNDARequest.Query().
			Where(trustcenterndarequest.ID(request.ID)).
			WithTrustCenterDocs(func(q *generated.TrustCenterDocQuery) {
				q.Select(trustcenterdoc.FieldID)
			}).
			Only(auth.WithInternalReadContext(ctx))
		if err != nil {
			return err
		}

		if err := activateNDAAccessGrant(ctx, m.Client(), signed); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to activate access grant for signed nda request")

			return err
		}
	}

	return nil
}

// activateNDAAccessGrant records the signed NDA on the access grant of the requester, creating the grant
// when the requester has none, and links the request to it. The grant scope comes from the access level
// and the documents of the request. A revoked grant stays revoked, only its signature is recorded.
// The request must be loaded with its documents
func activateNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) error {
	ownerID, err := trustCenterOwnerID(ctx, client, request.TrustCenterID)
	if err != nil {
		return err
	}

	address, err := mail.ParseAddress(request.Email)
	if err != nil {
		return err
	}

	email := strings.ToLower(address.Address)

	// the signer is anonymous and cannot read or write grants, the grant is written for the owning
	// organization; the request notifies the signer, so the grant does not send its own link
	grantCtx, err := withoutAccessGrantLink(auth.WithOrgInternalCaller(ctx, ownerID))
	if err != nil {
		return err
	}

	signedAt := time.Now()
	if request.SignedAt != nil {
		signedAt = time.Time(*request.SignedAt)
	}

	method := enums.AccessGrantApprovalMethodManual
	if request.AutoApproved || request.ApprovedByUserID == nil {
		method = enums.AccessGrantApprovalMethodAutomatic
	}

	grant, err := client.AccessGrant.Query().
		Where(accessgrant.TrustCenterID(request.TrustCenterID), accessgrant.Email(email)).
		Only(grantCtx)

	switch {
	case generated.IsNotFound(err):
		grant, err = createNDAAccessGrant(grantCtx, client, request, ownerID, email, signedAt, method)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	case grant.AgreementSignedAt == nil || grant.Status == enums.AccessGrantStatusPending:
		update := client.AccessGrant.UpdateOne(grant)

		if grant.AgreementSignedAt == nil {
			update.SetAgreementSignedAt(signedAt)
		}

		// a pending grant that was already approved becomes active when its agreement is recorded,
		// one that was not is approved by the approval of the request
		if grant.Status == enums.AccessGrantStatusPending && grant.GrantedAt == nil {
			update.SetStatus(enums.AccessGrantStatusActive).SetApprovalMethod(method).SetNillableGrantedByUserID(request.ApprovedByUserID)
		}

		if err := update.Exec(grantCtx); err != nil {
			return err
		}
	}

	if request.AccessGrantID != nil && *request.AccessGrantID == grant.ID {
		return nil
	}

	return client.TrustCenterNDARequest.UpdateOneID(request.ID).
		SetAccessGrantID(grant.ID).
		Exec(auth.WithInternalOperationContext(ctx))
}

// ConvertSignedNDARequest gives a request that was signed before access grants existed its access
// grant and removes the tuple that gave it access until now. The request must be loaded with its documents
func ConvertSignedNDARequest(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) error {
	if err := activateNDAAccessGrant(ctx, client, request); err != nil {
		return err
	}

	_, err := client.Authz.WriteTupleKeys(ctx, nil, []fgax.TupleKey{ndaSignedTuple(request.ID, request.TrustCenterID)})

	return err
}

// trustCenterOwnerID returns the organization that owns the trust center
func trustCenterOwnerID(ctx context.Context, client *generated.Client, trustCenterID string) (string, error) {
	return client.TrustCenter.Query().
		Where(trustcenter.ID(trustCenterID)).
		Select(trustcenter.FieldOwnerID).
		String(auth.WithInternalReadContext(ctx))
}

// createNDAAccessGrant creates the active access grant of a signed NDA request
func createNDAAccessGrant(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest, ownerID, email string, signedAt time.Time, method enums.AccessGrantApprovalMethod) (*generated.AccessGrant, error) {
	requested := lo.Map(request.Edges.TrustCenterDocs, func(doc *generated.TrustCenterDoc, _ int) string { return doc.ID })

	// a document may have stopped being grantable since it was requested, it is left out instead of failing the signature
	docIDs, err := grantableDocumentIDs(ctx, client, request.TrustCenterID, requested)
	if err != nil {
		return nil, err
	}

	scope := enums.AccessGrantScopeAll
	if request.AccessLevel == enums.TrustCenterNDARequestAccessLevelLimited {
		scope = enums.AccessGrantScopeSelected
	}

	create := client.AccessGrant.Create().
		SetOwnerID(ownerID).
		SetTrustCenterID(request.TrustCenterID).
		SetEmail(email).
		SetName(strings.TrimSpace(request.FirstName + " " + request.LastName)).
		SetNillableCompanyName(request.CompanyName).
		SetScope(scope).
		SetAgreementRequired(true).
		SetAgreementSignedAt(signedAt).
		SetStatus(enums.AccessGrantStatusActive).
		SetApprovalMethod(method).
		SetNillableGrantedByUserID(request.ApprovedByUserID).
		AddTrustCenterDocIDs(docIDs...)

	if request.ApprovedAt != nil {
		create.SetGrantedAt(time.Time(*request.ApprovedAt))
	}

	return create.Save(ctx)
}

// reopenRevokedNDARequest sends a repeat request from a requester whose access grant was revoked or
// deleted back for approval, any other repeat request is returned unchanged
func reopenRevokedNDARequest(ctx, queryCtx context.Context, m *generated.TrustCenterNDARequestMutation, existing *generated.TrustCenterNDARequest) (*generated.TrustCenterNDARequest, error) {
	if existing.Status != enums.TrustCenterNDARequestStatusSigned || existing.AccessGrantID == nil {
		return existing, nil
	}

	ownerID, err := trustCenterOwnerID(ctx, m.Client(), existing.TrustCenterID)
	if err != nil {
		return nil, err
	}

	// the requester is anonymous and cannot read grants, the grant is read with read only access
	// limited to the organization that owns the trust center
	held, err := m.Client().AccessGrant.Query().
		Where(accessgrant.ID(*existing.AccessGrantID), accessgrant.StatusNEQ(enums.AccessGrantStatusRevoked)).
		Exist(auth.WithCaller(ctx, &auth.Caller{OrganizationID: ownerID, Capabilities: auth.CapInternalRead}))
	if err != nil || held {
		return existing, err
	}

	return tx.FromContext(ctx).TrustCenterNDARequest.UpdateOne(existing).
		SetStatus(enums.TrustCenterNDARequestStatusNeedsApproval).
		Save(queryCtx)
}

// restoreSignedNDAAccess completes the approval of requests that were signed before their access grant
// was revoked or deleted: the grant is approved again, or replaced when it was deleted, and the request
// returns to signed without a new signature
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
			return nil, err
		}

		signed, err := m.Client().TrustCenterNDARequest.UpdateOneID(request.ID).
			SetStatus(enums.TrustCenterNDARequestStatusSigned).
			SetSignedAt(*request.SignedAt).
			Save(auth.WithInternalOperationContext(ctx))
		if err != nil {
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

func sendNDAApprovalRequestEmails(ctx context.Context, client *generated.Client, ndaRequest *generated.TrustCenterNDARequest, tc *generated.TrustCenter) error {
	internalCtx := auth.WithInternalReadContext(ctx)

	org, err := client.Organization.Query().
		Where(organization.IDEQ(tc.OwnerID)).
		Select(organization.FieldDisplayName).
		Only(internalCtx)
	if err != nil {
		return err
	}

	emails, err := getNDAApproverEmails(ctx, client, tc.OwnerID, tc.Edges.Setting)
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
		OrgID:          tc.OwnerID,
		RequesterName:  requesterName,
		RequesterEmail: ndaRequest.Email,
	})
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("could not send email to organization approvers")
	}

	return nil
}

func getNDAApproverEmails(ctx context.Context, client *generated.Client, ownerID string, setting *generated.TrustCenterSetting) ([]string, error) {
	ids, err := getNDAApproverUserIDs(ctx, client, ownerID, setting)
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

func getNDAApproverUserIDs(ctx context.Context, client *generated.Client, ownerID string, setting *generated.TrustCenterSetting) ([]string, error) {
	// approvers are read for the trust center owner org regardless of who made the request, both queries are pinned to it
	internalCtx := auth.WithInternalReadCrossOrgContext(ctx)

	if setting != nil && setting.NdaApproverGroupID != nil && *setting.NdaApproverGroupID != "" {
		var ids []string

		err := client.GroupMembership.Query().
			Where(groupmembership.GroupID(*setting.NdaApproverGroupID)).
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
