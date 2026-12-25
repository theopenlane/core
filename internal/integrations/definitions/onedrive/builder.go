package onedrive

import (
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/integrations/auth"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/microsoft"
	"github.com/theopenlane/core/v2/internal/integrations/registry"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
	"github.com/theopenlane/utils/jsonx"
)

// Builder returns the OneDrive definition builder with the supplied operator config applied
func Builder(cfg Config) registry.Builder {
	return registry.Builder(func() (types.Definition, error) {
		return types.Definition{
			ID:          definitionID.ID(),
			Family:      "Microsoft",
			DisplayName: "Microsoft OneDrive",
			Description: "Live, read-only integration with Microsoft OneDrive for document management and policy sync.",
			Category:    "document",
			DocsURL:     "https://docs.theopenlane.io/docs/platform/integrations/onedrive/overview",
			Tags:        []string{"document"},
			Active:      true,
			Visible:     true,
			OperatorConfig: &types.OperatorConfigRegistration{
				Schema: jsonx.SchemaFrom[Config](),
			},
			UserInput:    userInput.Registration(),
			Installation: installation.Registration(),
			Connections: []types.Connector{
				oneDriveConnection(oauthConnection.
					Name("OneDrive OAuth").
					Description("Connect your Microsoft account using OAuth to access OneDrive documents.").
					Recommended(), cfg, cfg.AppConfig),
				oneDriveConnection(legacyOauthConnection.
					Name("OneDrive OAuth (Legacy)").
					Description("Installations authorized before the Openlane app registration moved to Partner Organization, reconnect to move to the current connection.").
					Retired(), cfg, cfg.Legacy),
			},
			Operations: []types.OperationRegistration{
				documentExportOperation.Description("Download a OneDrive file and return its content").Registration(),
				types.OperationRefOf[FolderSync]().
					Ingests(runFolderSync).
					Policy(types.ExecutionPolicy{Reconcile: true}).
					Ingest(types.IngestContract{Schema: entityops.SchemaInternalPolicy.Name}).
					Schedule(gala.NewFullFetchSchedule()).
					Description("List document files in the configured OneDrive folder and emit policy ingest envelopes").
					Registration(),
			},
			Mappings: []types.MappingRegistration{
				{
					Schema: entityops.SchemaInternalPolicy.Name,
					Spec: types.MappingOverride{
						FilterExpr: "true",
						MapExpr:    mapExprInternalPolicy,
					},
				},
			},
		}, nil
	})
}

// oneDriveConnection completes a OneDrive OAuth connection that authenticates and refreshes against app
func oneDriveConnection(ref types.ConnectionRef[oneDriveCred], cfg Config, app microsoft.AppConfig) types.ConnectionRef[oneDriveCred] {
	return ref.
		Authenticates(auth.OAuthRegistration(auth.OAuthRegistrationOptions[oneDriveCred]{
			Config: auth.OAuthConfig{ //nolint:gosec
				ClientID:     app.ApplicationID,
				ClientSecret: app.ClientSecret,
				AuthURL:      microsoft.AuthorizeURL(microsoft.CommonTenant),
				TokenURL:     microsoft.TokenURL(microsoft.CommonTenant),
				RedirectURL:  app.RedirectURL,
				Scopes: []string{
					"https://graph.microsoft.com/Files.Read",
					"https://graph.microsoft.com/Files.Read.All",
					"https://graph.microsoft.com/Sites.Read.All",
					"https://graph.microsoft.com/User.Read",
					"offline_access",
				},
			},
			Material:              newOneDriveCred,
			EncodeCredentialError: ErrCredentialEncode,
		})).
		Provides(clientBuilder(cfg, app)).
		Verified(verify).
		Disconnects("Removes the stored OAuth credential from Openlane. To fully revoke access, remove the Openlane app from your Microsoft account under Account settings > Privacy.", nil)
}

// newOneDriveCred maps completed OAuth material to the OneDrive credential
func newOneDriveCred(material auth.OAuthMaterial) (oneDriveCred, error) {
	return oneDriveCred{
		AccessToken:  material.AccessToken,
		RefreshToken: material.RefreshToken,
		Expiry:       material.Expiry,
	}, nil
}
