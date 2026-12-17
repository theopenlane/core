package onedrive

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"

	msgraphsdk "github.com/microsoftgraph/msgraph-sdk-go"
	msgraphshares "github.com/microsoftgraph/msgraph-sdk-go/shares"
	"github.com/samber/lo"

	"github.com/theopenlane/core/v2/internal/integrations/definitions/microsoft"
	"github.com/theopenlane/core/v2/internal/integrations/providerkit"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/logx"
)

// graphBaseURL is the Microsoft Graph v1.0 root used for raw drive requests
const graphBaseURL = "https://graph.microsoft.com/v1.0"

// clientBuilder returns the OneDrive Graph client builder refreshing tokens against app, bound to the operator config
func clientBuilder(cfg Config, app microsoft.AppConfig) func(context.Context, types.ConnectionRequest[oneDriveCred]) (*DriveClient, error) {
	return func(ctx context.Context, req types.ConnectionRequest[oneDriveCred]) (*DriveClient, error) {
		cred := req.Credential

		if cred.AccessToken == "" {
			return nil, ErrOAuthTokenMissing
		}

		graph, ts, err := app.NewDelegatedGraphClient(ctx, microsoft.CommonTenant, providerkit.OAuthToken(cred.AccessToken, cred.RefreshToken, cred.Expiry))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("error building onedrive client")
			return nil, ErrClientBuildFailed
		}

		client := &DriveClient{Graph: graph, TS: ts, Cfg: cfg}

		if req.Integration == nil {
			return client, nil
		}

		input, err := userInput.Decode(req.Integration)
		if err != nil {
			return nil, ErrUserInputDecode
		}

		if strings.TrimSpace(input.SharePointURL) == "" {
			return client, nil
		}

		client.DriveID, err = resolveSharedDriveID(ctx, graph, input.SharePointURL)
		if err != nil {
			return nil, err
		}

		return client, nil
	}
}

// resolveSharedDriveID returns the drive that holds the item a SharePoint link points to
func resolveSharedDriveID(ctx context.Context, graph *msgraphsdk.GraphServiceClient, link string) (string, error) {
	reqCfg := &msgraphshares.ItemDriveItemRequestBuilderGetRequestConfiguration{
		QueryParameters: &msgraphshares.ItemDriveItemRequestBuilderGetQueryParameters{
			Select: []string{"id", "parentReference"},
		},
	}

	item, err := graph.Shares().BySharedDriveItemId(encodeSharingURL(link)).DriveItem().Get(ctx, reqCfg)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("sharepoint_url", link).Msg("onedrive: failed to resolve sharepoint link")
		return "", graphError(ErrDriveResolveFailed, err)
	}

	if item.GetParentReference() == nil || lo.FromPtr(item.GetParentReference().GetDriveId()) == "" {
		return "", ErrDriveResolveFailed
	}

	return lo.FromPtr(item.GetParentReference().GetDriveId()), nil
}

// encodeSharingURL encodes a sharing link as a Graph shares API token
func encodeSharingURL(link string) string {
	return "u!" + base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(link)))
}

// driveURL returns the Graph URL of the configured drive, the user's own OneDrive when no drive was chosen
func (c DriveClient) driveURL() string {
	if c.DriveID == "" {
		return graphBaseURL + "/me/drive"
	}

	return graphBaseURL + "/drives/" + url.PathEscape(c.DriveID)
}

// itemURL returns the Graph URL of one item in the configured drive
func (c DriveClient) itemURL(itemID string) string {
	return c.driveURL() + "/items/" + url.PathEscape(itemID)
}
