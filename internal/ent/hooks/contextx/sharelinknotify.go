package contextx

import (
	"context"

	utilsctx "github.com/theopenlane/utils/contextx"
)

// shareLinkNotifyKey marks a share link create as asking for the share URL to be emailed to the recipients
var shareLinkNotifyKey = utilsctx.NewKey[bool]()

// WithShareLinkNotify returns a new context that opts the share link create into emailing the share URL to the recipients
func WithShareLinkNotify(ctx context.Context) context.Context {
	return shareLinkNotifyKey.Set(ctx, true)
}

// ShareLinkNotifyRequested reports whether the share link create asked for the share URL to be emailed to the recipients
func ShareLinkNotifyRequested(ctx context.Context) bool {
	notify, _ := shareLinkNotifyKey.Get(ctx)

	return notify
}
