package entitlements_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stripe/stripe-go/v87"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/pkg/entitlements"
	"github.com/theopenlane/core/v2/pkg/entitlements/mocks"
)

// helper to create a Stripe client returning provided prices from ListPrices
func setupPriceClient(prices []*stripe.Price, err error) (*entitlements.StripeClient, *mocks.MockStripeBackend) {
	backend := new(mocks.MockStripeBackend)
	backends := &stripe.Backends{API: backend, Connect: backend, Uploads: backend}

	backend.On("CallRaw", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		out := args.Get(4) // this is *v1SearchPage[*stripe.Price] now, but unexported

		// Build a payload that matches Stripe search response shape
		payload := map[string]any{
			"object":   "search_result",
			"data":     prices, // prices := []*stripe.Price{...}
			"has_more": false,
		}

		b, _ := json.Marshal(payload)
		_ = json.Unmarshal(b, out)
	}).Return(err)

	sc := entitlements.StripeClient{Client: stripe.NewClient("sk_test", stripe.WithBackends(backends))}
	return &sc, backend
}

func TestFindPriceForProductByLookupKey(t *testing.T) {
	ctx := context.Background()
	price := &stripe.Price{ID: "price_1", LookupKey: "basic", Product: &stripe.Product{ID: "prod_1"}}
	sc, _ := setupPriceClient([]*stripe.Price{price}, nil)

	found, err := sc.FindPriceForProduct(ctx, "prod_1", "", 0, "", "", "", "basic", nil)
	assert.Check(t, err)
	assert.Check(t, is.DeepEqual(price, found))
}

func TestFindPriceForProductByAttributes(t *testing.T) {
	ctx := context.Background()
	price := &stripe.Price{
		ID:         "price_1",
		UnitAmount: 1000,
		Currency:   "usd",
		Nickname:   "basic",
		LookupKey:  "basic",
		Recurring:  &stripe.PriceRecurring{Interval: "month"},
		Product:    &stripe.Product{ID: "prod_1"},
		Metadata:   map[string]string{"managed_by": "openlane"},
	}
	sc, _ := setupPriceClient([]*stripe.Price{price}, nil)

	found, err := sc.FindPriceForProduct(ctx, "prod_1", "", 1000, "usd", "month", "basic", "", map[string]string{"managed_by": "openlane"})
	assert.Check(t, err)
	assert.Check(t, is.DeepEqual(price, found))
}

func TestFindQuarterlyPrice(t *testing.T) {
	monthly := &stripe.Price{
		ID: "price_monthly",
		Product: &stripe.Product{
			ID: "prod_1",
		},
		Recurring: &stripe.PriceRecurring{
			Interval:      stripe.PriceRecurringIntervalMonth,
			IntervalCount: 1,
		},
	}

	quarterly := &stripe.Price{
		ID:      "price_quarterly",
		Product: monthly.Product,
		Recurring: &stripe.PriceRecurring{
			Interval:      stripe.PriceRecurringIntervalMonth,
			IntervalCount: 3,
		},
	}

	sc, _ := setupPriceClient([]*stripe.Price{monthly, quarterly}, nil)
	ctx := context.Background()

	found, err := sc.FindPriceForProduct(ctx, "prod_1", "", 0, "", entitlements.PriceIntervalQuarter, "", "", nil)

	assert.NilError(t, err)
	assert.Assert(t, is.DeepEqual(quarterly, found))

	prices := sc.GetPricesMapped(ctx)

	assert.Assert(t, is.Len(prices, 2))
	assert.Check(t, is.Equal(entitlements.PriceIntervalMonth, prices[0].Interval))
	assert.Check(t, is.Equal(entitlements.PriceIntervalQuarter, prices[1].Interval))
}

func TestFindPriceForProductNoMatch(t *testing.T) {
	ctx := context.Background()
	price := &stripe.Price{ID: "price_1", LookupKey: "basic", Product: &stripe.Product{ID: "prod_1"}}
	sc, _ := setupPriceClient([]*stripe.Price{price}, nil)

	found, err := sc.FindPriceForProduct(ctx, "prod_1", "", 2000, "usd", "month", "", "", nil)
	assert.Check(t, err)
	assert.Check(t, is.Nil(found))
}

func TestFindPriceForProductListError(t *testing.T) {
	sc, _ := setupPriceClient(nil, errMock)
	found, err := sc.FindPriceForProduct(context.Background(), "prod_1", "", 0, "", "", "", "", nil)
	assert.Check(t, err != nil)
	assert.Check(t, is.Nil(found))
}

func TestUpdatePriceMetadata(t *testing.T) {
	ctx := context.Background()
	expected := &stripe.Price{ID: "price_1"}

	backend := new(mocks.MockStripeBackend)
	backends := &stripe.Backends{API: backend, Connect: backend, Uploads: backend}

	metadata := map[string]string{"managed_by": "openlane"}

	backend.On("Call", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		params := args.Get(3).(*stripe.PriceUpdateParams)
		assert.Check(t, is.DeepEqual(metadata, params.Metadata))
		resp := args.Get(4).(*stripe.Price)
		*resp = *expected
	}).Return(nil)

	sc := entitlements.StripeClient{Client: stripe.NewClient("sk_test", stripe.WithBackends(backends))}

	p, err := sc.UpdatePriceMetadata(ctx, "price_1", metadata)
	assert.Check(t, err)
	assert.Check(t, is.DeepEqual(expected, p))
}
