package interceptors

import (
	"entgo.io/ent/dialect/sql"

	"github.com/theopenlane/core/v2/internal/ent/generated/note"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterfaq"
)

// AnonScopeNote limits anonymous trust center callers to the public posts and faq notes of the active trust center
func AnonScopeNote(trustCenterID string) func(*sql.Selector) {
	return note.And(
		note.Or(note.IsPublic(true), note.IsPublicIsNil()),
		note.Or(
			note.TrustCenterID(trustCenterID),
			note.HasTrustCenterFaqsWith(trustcenterfaq.TrustCenterID(trustCenterID)),
		),
	)
}
