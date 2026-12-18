package onedrive

import (
	"time"

	msgraphsdk "github.com/microsoftgraph/msgraph-sdk-go"
	"github.com/samber/lo"
	"golang.org/x/oauth2"

	"github.com/theopenlane/core/v2/internal/integrations/types"
)

const (
	// oauthRevision is the revision used for the latest oauth connection
	oauthRevision = 2
)

var (
	// definitionID is the stable identifier for the OneDrive integration definition
	definitionID = types.NewDefinitionRef("def_01K0ONEDRIVE00000000000001")
	// installation is the installation metadata layout
	installation = types.InstallationOf[InstallationMetadata]()
	// oauthConnection is the OneDrive OAuth connection under the current app registration
	oauthConnection = types.ConnectionOf[oneDriveCred]().Revision(oauthRevision)
	// legacyOauthConnection is the retired connection for installations authorized against the app registration used before the tenant move
	legacyOauthConnection = types.ConnectionOf[oneDriveCred]()
	// userInput is the installation user input layout
	userInput = types.UserInputRefOf[UserInput]()
)

// oneDriveCred holds the provider-owned credential material for a OneDrive installation
type oneDriveCred struct {
	// AccessToken is the OAuth2 access token
	AccessToken string `json:"accessToken"`
	// RefreshToken is the OAuth2 refresh token
	RefreshToken string `json:"refreshToken,omitempty"`
	// Expiry is the token expiration time
	Expiry *time.Time `json:"expiry,omitempty"`
}

// DriveClient wraps the Graph client for OneDrive operations
type DriveClient struct {
	// Graph is the authenticated Microsoft Graph service client
	Graph *msgraphsdk.GraphServiceClient
	// TS is the OAuth2 token source used to obtain access tokens for plain HTTP requests
	TS oauth2.TokenSource
	// Cfg is the operator-level configuration for export operations
	Cfg Config
	// DriveID is the drive resolved from the installation's SharePoint link, empty for the user's own OneDrive
	DriveID string
}

// UserInput holds installation-specific configuration collected from the user
type UserInput struct {
	// Primary marks this installation as the authoritative OneDrive source for live document exports
	Primary bool `json:"primary,omitempty" jsonschema:"title=Primary"`
	// SharePointURL is a link to a SharePoint document library or folder, empty to use the signed-in user's OneDrive
	SharePointURL string `json:"sharePointUrl,omitempty" jsonschema:"title=SharePoint Library Link,description=Link to a SharePoint document library or folder. Leave empty to use your own OneDrive"`
}

// InstallationMetadata holds the stable OneDrive target selected for one installation
type InstallationMetadata struct {
	// TenantID is the Microsoft Entra tenant identifier
	TenantID string `json:"tenantId,omitempty" jsonschema:"title=Tenant ID"`
	// Domain is the primary domain of the Microsoft tenant
	Domain string `json:"domain,omitempty" jsonschema:"title=Domain"`
	// DriveID is the OneDrive drive identifier, the identity for personal accounts that carry no tenant
	DriveID string `json:"driveId,omitempty" jsonschema:"title=Drive ID"`
	// OwnerName is the display name of the drive owner
	OwnerName string `json:"ownerName,omitempty" jsonschema:"title=Owner Name"`
}

// DefinitionID returns the stable definition identifier for the OneDrive integration
func DefinitionID() string {
	return definitionID.ID()
}

// ExportOperationName returns the registered operation name for the document export operation
func ExportOperationName() string {
	return documentExportOperation.Name()
}

// InstallationIdentity implements types.InstallationIdentifiable
func (m InstallationMetadata) InstallationIdentity() types.IntegrationInstallationIdentity {
	return types.IntegrationInstallationIdentity{
		ExternalName: lo.CoalesceOrEmpty(m.Domain, m.OwnerName),
		ExternalID:   lo.CoalesceOrEmpty(m.TenantID, m.DriveID),
	}
}
