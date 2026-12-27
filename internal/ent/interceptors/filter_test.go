package interceptors

import (
	"context"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
)

type mockQuery struct {
	typ        string
	predicates []func(*sql.Selector)
}

func (m *mockQuery) Type() string                 { return m.typ }
func (m *mockQuery) Limit(int)                    {}
func (m *mockQuery) Offset(int)                   {}
func (m *mockQuery) Unique(bool)                  {}
func (m *mockQuery) Order(...func(*sql.Selector)) {}
func (m *mockQuery) WhereP(ps ...func(*sql.Selector)) {
	m.predicates = append(m.predicates, ps...)
}

func orgQuery() intercept.Query { return &mockQuery{typ: "Organization"} }

func alwaysSkip(_ context.Context) bool  { return true }
func neverSkip(_ context.Context) bool   { return false }
func alwaysForce(_ context.Context) bool { return true }

func TestSkipFilter(t *testing.T) {
	tests := []struct {
		name        string
		ctx         context.Context
		q           intercept.Query
		forceFilter SkipperFunc
		customSkip  SkipperFunc
		want        bool
	}{
		{
			name:        "internal request context skips regardless of forceFilter",
			ctx:         auth.WithInternalCrossOrgContext(context.Background()),
			forceFilter: alwaysForce,
			want:        true,
		},
		{
			name:        "history request context skips regardless of forceFilter",
			ctx:         history.WithContext(context.Background()),
			forceFilter: alwaysForce,
			want:        true,
		},
		{
			name: "support caller skips result filtering",
			ctx: auth.WithCaller(context.Background(), auth.NewOrgSupportCaller(
				"01KY55W68HBPEA5X1E5Y0DGEFD",
				auth.SupportSubjectID,
				"Openlane Support",
				"support@theopenlane.io",
			)),
			q:           &mockQuery{},
			forceFilter: alwaysForce,
			want:        true,
		},
		{
			name: "organization scope check returns allow when forceFilter is nil",
			ctx:  context.Background(),
			q:    orgQuery(),
			want: true,
		},
		{
			name:        "forceFilter prevents scope check from skipping for Organization",
			ctx:         context.Background(),
			q:           orgQuery(),
			forceFilter: alwaysForce,
			want:        false,
		},
		{
			name:        "forceFilter does not block customSkipperFunc",
			ctx:         context.Background(),
			q:           orgQuery(),
			forceFilter: alwaysForce,
			customSkip:  alwaysSkip,
			want:        true,
		},

		{
			name: "no skip reasons does not skip",
			ctx:  context.Background(),
			q:    &mockQuery{},
			want: false,
		},
		{
			name:        "forceFilter alone does not skip",
			ctx:         context.Background(),
			q:           &mockQuery{},
			forceFilter: alwaysForce,
			want:        false,
		},
		{
			name:       "customSkipperFunc returning true skips",
			ctx:        context.Background(),
			q:          &mockQuery{},
			customSkip: alwaysSkip,
			want:       true,
		},
		{
			name:       "customSkipperFunc returning false does not skip",
			ctx:        context.Background(),
			q:          &mockQuery{},
			customSkip: neverSkip,
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got bool
			if tt.customSkip != nil {
				got = skipFilter(tt.ctx, tt.q, tt.forceFilter, tt.customSkip)
			} else {
				got = skipFilter(tt.ctx, tt.q, tt.forceFilter)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestAddHistoryOrgFilter(t *testing.T) {
	SetOwnerParent("trust_center_nda_request", "trust_center")

	const orgID = "01KY55W68HBPEA5X1E5Y0DGEFD"

	user := &auth.Caller{SubjectID: "user", OrganizationIDs: []string{orgID}}
	support := auth.NewOrgSupportCaller(orgID, auth.SupportSubjectID, "Openlane Support", "support@theopenlane.io")

	tests := []struct {
		name        string
		queryType   string
		caller      *auth.Caller
		contains    []string
		notContains string
		wantErr     error
	}{
		{
			name:      "org owned schema includes system owned records",
			queryType: "ControlHistory",
			caller:    user,
			contains:  []string{`"owner_id" IN ($1)`, `"owner_id" IS NULL`},
		},
		{
			name:      "schema owned by a parent uses the parent organization",
			queryType: "TrustCenterNDARequestHistory",
			caller:    user,
			contains:  []string{`"trust_center_id" IN (SELECT`, `"trust_centers"`},
		},
		{
			name:      "organization uses its own id",
			queryType: "OrganizationHistory",
			caller:    user,
			contains:  []string{`"ref" IN ($1)`},
		},
		{
			name:      "file includes files with no organization",
			queryType: "FileHistory",
			caller:    user,
			contains:  []string{`"organization_files"`, "NOT IN"},
		},
		{
			name:        "file excludes files with no organization for support",
			queryType:   "FileHistory",
			caller:      support,
			contains:    []string{`"organization_files"`},
			notContains: "NOT IN",
		},
		{
			name:      "schema with no owner or parent is refused",
			queryType: "TrustCenterFAQHistory",
			caller:    user,
			wantErr:   ErrRetrievingObjects,
		},
		{
			name:      "unknown schema is refused",
			queryType: "UnknownHistory",
			caller:    user,
			wantErr:   ErrRetrievingObjects,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := &mockQuery{typ: tt.queryType}

			err := addHistoryOrgFilter(context.Background(), q, tt.caller)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
				return
			}

			assert.NilError(t, err)

			selector := sql.Dialect(dialect.Postgres).Select("*").From(sql.Table("history"))
			for _, predicate := range q.predicates {
				predicate(selector)
			}

			query, args := selector.Query()
			for _, want := range tt.contains {
				assert.Check(t, is.Contains(query, want))
			}

			if tt.notContains != "" {
				assert.Check(t, !strings.Contains(query, tt.notContains))
			}

			assert.Check(t, is.Contains(args, orgID))
		})
	}
}
