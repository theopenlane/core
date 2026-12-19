package handlers

import (
	"context"
	"strings"

	"github.com/stripe/stripe-go/v87"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/models"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationbrandingsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmodule"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgprice"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgproduct"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/pkg/entitlements"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
	"github.com/theopenlane/logx"

	em "github.com/theopenlane/core/v2/internal/entitlements/entmapping"
)

// syncSubscriptionItemsWithStripe ensures OrgProduct, OrgPrice, and OrgModule
// records exist and are updated based on the given Stripe subscription data.
func (h *Handler) syncSubscriptionItemsWithStripe(ctx context.Context, subscription *stripe.Subscription, items []*stripe.SubscriptionItem, subStatus stripe.SubscriptionStatus) error {
	orgSub, err := getOrgSubscription(ctx, subscription)
	if err != nil {
		return err
	}

	var existingModules []models.OrgModule

	for _, item := range items {
		if item.Price == nil || item.Price.Product == nil {
			continue
		}

		prod, err := upsertOrgProduct(ctx, orgSub, item.Price.Product)
		if err != nil {
			return err
		}

		logx.FromContext(ctx).Info().Str("product_id", prod.StripeProductID).Msg("org product created")

		price, err := upsertOrgPrice(ctx, orgSub, prod, item.Price)
		if err != nil {
			return err
		}

		logx.FromContext(ctx).Info().Str("price_subscription_ID", price.SubscriptionID).Msg("org price created for subscription")

		mod, err := upsertOrgModule(ctx, orgSub, price, item, h.Entitlements, string(subStatus))
		if err != nil {
			return err
		}

		existingModules = append(existingModules, mod.Module)
	}

	err = reconcileModules(ctx, orgSub, existingModules)
	if err != nil {
		return err
	}

	return nil
}

// upsertOrgProduct creates or updates an OrgProduct based on the Stripe product data
func upsertOrgProduct(ctx context.Context, orgSub *ent.OrgSubscription, p *stripe.Product) (*ent.OrgProduct, error) {
	allowCtx := auth.WithOrgInternalCaller(ctx, orgSub.OwnerID)
	tx := transaction.FromContext(ctx)

	existing, err := tx.OrgProduct.Query().Where(orgproduct.StripeProductID(p.ID), orgproduct.SubscriptionID(orgSub.ID)).Only(allowCtx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}

	if ent.IsNotFound(err) {
		builder := tx.OrgProduct.Create().
			SetOwnerID(orgSub.OwnerID).
			SetSubscriptionID(orgSub.ID)
		em.ApplyStripeProduct(builder, p)

		return builder.Save(allowCtx)
	}

	builder := tx.OrgProduct.UpdateOne(existing)

	em.ApplyStripeProduct(builder, p)

	_, err = builder.Save(allowCtx)

	return existing, err
}

// upsertOrgPrice creates or updates an OrgPrice based on the Stripe price data
func upsertOrgPrice(ctx context.Context, orgSub *ent.OrgSubscription, prod *ent.OrgProduct, price *stripe.Price) (*ent.OrgPrice, error) {
	allowCtx := auth.WithOrgInternalCaller(ctx, orgSub.OwnerID)
	tx := transaction.FromContext(ctx)

	existing, err := tx.OrgPrice.Query().Where(orgprice.StripePriceID(price.ID), orgprice.SubscriptionID(orgSub.ID)).Only(allowCtx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}

	if ent.IsNotFound(err) {
		builder := tx.OrgPrice.Create().
			SetOwnerID(orgSub.OwnerID).
			SetSubscriptionID(orgSub.ID).
			SetProductID(prod.ID)

		em.ApplyStripePrice(builder, price)

		return builder.Save(allowCtx)
	}

	builder := tx.OrgPrice.UpdateOne(existing)

	em.ApplyStripePrice(builder, price)

	builder.SetProductID(prod.ID)

	_, err = builder.Save(allowCtx)

	return existing, err
}

// upsertOrgModule creates or updates an OrgModule based on the Stripe subscription item data
func upsertOrgModule(ctx context.Context, orgSub *ent.OrgSubscription, price *ent.OrgPrice, item *stripe.SubscriptionItem,
	client *entitlements.StripeClient, status string) (*ent.OrgModule, error) {
	if item.Price == nil {
		return nil, nil
	}

	allowCtx := auth.WithOrgInternalCaller(ctx, orgSub.OwnerID)
	tx := transaction.FromContext(ctx)

	productMetadata := em.GetProductMetadata(ctx, item.Price.Product, client)
	moduleKey := strings.TrimSpace(productMetadata["module"])

	if moduleKey == models.CatalogTrustCenterModule.String() {
		// check for trustcenter existence for this org user
		exists, err := tx.TrustCenter.Query().Where(trustcenter.OwnerID(orgSub.OwnerID)).
			Exist(allowCtx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("could not query for trustcenter existence while syncing modules")
			return nil, err
		}

		// if for some reason they do not have the trustcenter, then create it
		if !exists {
			err = tx.TrustCenter.Create().SetOwnerID(orgSub.OwnerID).
				Exec(allowCtx)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error creating trust center")
				return nil, err
			}
		}
	}

	// include softdeleted modules in the query
	// if the module was previously marked as deleted, bring it back
	// instead of making a new record/row
	queryCtx := entx.SkipSoftDelete(allowCtx)

	existing, err := tx.OrgModule.Query().Where(
		orgmodule.And(
			orgmodule.ModuleEQ(models.OrgModule(moduleKey)),
			orgmodule.OwnerID(orgSub.OwnerID),
		),
		orgmodule.SubscriptionID(orgSub.ID)).Only(queryCtx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}

	if ent.IsNotFound(err) {
		builder := tx.OrgModule.Create().
			SetOwnerID(orgSub.OwnerID).
			SetSubscriptionID(orgSub.ID).
			SetPriceID(price.ID)

		em.ApplyStripeSubscriptionItem(ctx, builder, item, client, status)

		return builder.Save(allowCtx)
	}

	builder := tx.OrgModule.UpdateOne(existing)

	em.ApplyStripeSubscriptionItem(ctx, builder, item, client, status)

	builder.SetPriceID(price.ID)

	if !existing.DeletedAt.IsZero() {
		builder.ClearDeletedAt().ClearDeletedBy()
	}

	return builder.Save(allowCtx)
}

// reconcileModules makes sure to match the modules accessible to the org
// with what is in stripe
func reconcileModules(ctx context.Context, orgSub *ent.OrgSubscription, currentModules []models.OrgModule) error {
	allowCtx := auth.WithOrgInternalCaller(ctx, orgSub.OwnerID)
	tx := transaction.FromContext(ctx)

	_, err := tx.OrgModule.Delete().Where(
		orgmodule.And(
			orgmodule.OwnerID(orgSub.OwnerID),
			orgmodule.SubscriptionID(orgSub.ID),
			orgmodule.ModuleNotIn(currentModules...),
		),
	).Exec(allowCtx)

	if err != nil {
		return err
	}

	if err := reconcileBrandingForTrustCenter(allowCtx, orgSub.OwnerID); err != nil {
		return err
	}

	return reconcileBrandingForAssessment(allowCtx, orgSub.OwnerID)
}

// TODO: reconcile remove_share_link_branding from a share link branding addon once it is in the catalog; until then
// nothing sets the flag and share pages always show the Openlane footer
func reconcileBrandingForAssessment(ctx context.Context, organizationID string) error {
	tx := transaction.FromContext(ctx)

	ok, err := tx.OrgModule.Query().Where(
		orgmodule.OwnerID(organizationID),
		orgmodule.ModuleEQ(models.CatalogBrandingAssessmentAddon),
		orgmodule.Active(true),
	).Exist(ctx)
	if err != nil {
		return err
	}

	return tx.OrganizationBrandingSetting.Update().
		Where(organizationbrandingsetting.OrganizationID(organizationID)).
		SetRemoveAssessmentBranding(ok).
		Exec(ctx)
}

func reconcileBrandingForTrustCenter(ctx context.Context, ownerID string) error {

	tx := transaction.FromContext(ctx)

	ok, err := tx.OrgModule.Query().Where(
		orgmodule.OwnerID(ownerID),
		orgmodule.ModuleEQ(models.CatalogBrandingTrustcenterAddon),
		orgmodule.Active(true),
	).Exist(ctx)
	if err != nil {
		return err
	}

	ts, err := tx.TrustCenter.Query().
		Where(trustcenter.OwnerID(ownerID)).
		Select(trustcenter.FieldID).
		First(ctx)
	if ent.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return err
	}

	return tx.TrustCenterSetting.Update().
		Where(trustcentersetting.TrustCenterID(ts.ID)).
		SetRemoveBranding(ok).
		Exec(ctx)
}

// removeAllModules drops all modules except the base one
func (h *Handler) removeAllModules(ctx context.Context, subscription *stripe.Subscription) error {
	orgSub, err := getOrgSubscription(ctx, subscription)
	if err != nil {
		return err
	}

	allowCtx := auth.WithOrgInternalCaller(ctx, orgSub.OwnerID)
	tx := transaction.FromContext(ctx)

	_, err = tx.OrgModule.Delete().Where(
		orgmodule.And(
			orgmodule.OwnerID(orgSub.OwnerID),
			orgmodule.SubscriptionID(orgSub.ID),
			orgmodule.ModuleNEQ(models.CatalogBaseModule),
		),
	).Exec(allowCtx)

	if err != nil {
		return err
	}

	if err := reconcileBrandingForTrustCenter(allowCtx, orgSub.OwnerID); err != nil {
		return err
	}

	return reconcileBrandingForAssessment(allowCtx, orgSub.OwnerID)
}
