package interceptors

import (
	"context"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/generated/note"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterfaq"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

// AnonScopeNote limits anonymous callers to the posts and faq notes of the trust center
func AnonScopeNote(trustCenterID string) func(*sql.Selector) {
	return note.Or(
		note.TrustCenterID(trustCenterID),
		note.HasTrustCenterFaqsWith(trustcenterfaq.TrustCenterID(trustCenterID)),
	)
}

// InterceptorNoteVisibility limits trust center callers without an access grant to public notes
func InterceptorNoteVisibility() ent.Interceptor {
	return intercept.TraverseFunc(func(ctx context.Context, q intercept.Query) error {
		if auth.HasCrossOrgCapabilities(ctx) || !auth.IsTrustCenterFromContext(ctx) {
			return nil
		}

		// the credential of an access grant is only accepted while the grant is active
		if caller, ok := auth.CallerFromContext(ctx); ok && strings.HasPrefix(caller.SubjectID, authmanager.AnonAccessGrantJWTPrefix) {
			return nil
		}

		q.WhereP(note.IsPublic(true))

		return nil
	})
}
