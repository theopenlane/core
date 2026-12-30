package openapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/fgascopes"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/common/storagetypes"

	"github.com/theopenlane/utils/passwd"
)

// ExampleProvider interface allows response models to provide their own examples
// This eliminates the need for separate Example* variables and static switch statements
type ExampleProvider interface {
	ExampleResponse() any
}

// ExampleSetProvider interface allows models to explicitly register their curated named examples
// for the OpenAPI spec; it takes precedence over ExampleProvider and supports several examples per
// model, keyed by the example name published in the spec
type ExampleSetProvider interface {
	ExampleSet() map[string]any
}

var (
	errProviderRequired      = errors.New("provider parameter is required")
	errIntegrationIDRequired = errors.New("integration ID is required")
)

const (
	exampleUserULID        = "01K9MJ23ND309PAN0ZV1ECFYT7"
	exampleUserAltULID     = "01K9MJ23ND309PAN0ZQFK6N2R3"
	exampleOrgULID         = "01K9MJ3PD7XKJSCT9ZWYGW9CVE"
	exampleOrgAltULID      = "01K9MJ23ND309PAN0ZTX6ESG47"
	exampleJoinedOrgULID   = "01K9MJ23ND309PAN0ZWTN4C0PJ"
	exampleSessionULID     = "01K9MJ23ND309PAN0Z6GN2BH90"
	exampleTokenULID       = "01K9MJ23ND309PAN0ZA9XQ3MFH" // #nosec G101 -- example token placeholder used only in docs
	exampleIntegrationULID = "01K9MJ23ND309PAN0ZNKQ6HB5S"
)

func exampleULID(key string) string {
	switch key {
	case "user":
		return exampleUserULID
	case "user_alt":
		return exampleUserAltULID
	case "organization":
		return exampleOrgULID
	case "organization_alt":
		return exampleOrgAltULID
	case "joined_org":
		return exampleJoinedOrgULID
	case "session":
		return exampleSessionULID
	case "token":
		return exampleTokenULID
	case "integration":
		return exampleIntegrationULID
	default:
		return exampleUserULID
	}
}

var exampleBaseTime = time.Date(2025, time.January, 1, 12, 0, 0, 0, time.UTC)

func exampleTime(offset time.Duration) time.Time {
	return exampleBaseTime.Add(offset)
}

// =========
// Auth Data
// =========

type AuthData struct {
	// AccessToken is the access_token value
	AccessToken string `json:"access_token" description:"The access token to be used for authentication"`
	// RefreshToken is the refresh_token value
	RefreshToken string `json:"refresh_token,omitempty" description:"The refresh token to be used to refresh the access token after it expires"`
	// Session is the session value
	Session string `json:"session,omitempty" description:"The short-lived session token required for authentication"`
	// TokenType is the token_type value
	TokenType string `json:"token_type,omitempty" description:"The type of token being returned" example:"bearer"`
}

type AuthSecurityRequirements struct {
	// NeedsSSO is the needs_sso value
	NeedsSSO bool `json:"needs_sso,omitempty"`
	// TFASetupRequired is the tfa_required value
	TFASetupRequired bool `json:"tfa_required,omitempty"`
	// NeedsLogin is set when the user must confirm their own credentials to continue
	NeedsLogin bool `json:"needs_login,omitempty"`
}

// =========
// LOGIN
// =========

// LoginRequest contains credentials for user authentication
type LoginRequest struct {
	// Username is the username value
	Username string `json:"username" description:"The email address associated with the existing account" example:"jsnow@example.com"`
	// Password is the password value
	Password string `json:"password" description:"The password associated with the account" example:"Wint3rIsC0ming123!"`
	// TargetOrganizationID is only used for the Openlane support login path to scope the support session
	TargetOrganizationID string `json:"target_organization_id,omitempty" description:"For Openlane support login only: the organization to access"`
	// Reason is only used for the Openlane support login path to record why support is accessing the org
	Reason string `json:"reason,omitempty" description:"For Openlane support login only: the reason for accessing the organization"`
}

// ConfirmLoginRequest holds the credential a signed in user confirms their account with
type ConfirmLoginRequest struct {
	// Password is the password of the signed in user
	Password string `json:"password,omitempty" description:"The password associated with the account"`
	// AuthProvider is the social provider that issued the client token
	AuthProvider string `json:"authProvider,omitempty" description:"The provider that issued the client token, e.g. google, github" example:"google"`
	// ClientToken is the access token issued by the social provider
	ClientToken string `json:"clientToken,omitempty" description:"The token provided by the external provider"`
}

// Validate ensures a password or a provider token is set on the ConfirmLoginRequest
func (r *ConfirmLoginRequest) Validate() error {
	switch {
	case r.Password != "":
		return nil
	case r.AuthProvider == "":
		return rout.NewMissingRequiredFieldError("password")
	case r.ClientToken == "":
		return rout.NewMissingRequiredFieldError("clientToken")
	}

	return nil
}

// ExampleSet returns the curated named examples published for ConfirmLoginRequest in the OpenAPI spec
func (ConfirmLoginRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ConfirmLoginPasswordRequest": ConfirmLoginRequest{
			Password: "mitb!",
		},
	}
}

// LoginResponse contains authentication tokens and user information after successful login
type LoginResponse struct {
	// Reply is the reply value
	rout.Reply
	// AuthData is the authdata value
	AuthData
	AuthSecurityRequirements
	// TFAEnabled is the tfa_enabled value
	TFAEnabled bool `json:"tfa_enabled,omitempty"`
	// RedirectURI directs the caller to a second factor identity provider; set for the Openlane support login path
	RedirectURI string `json:"redirect_uri,omitempty"`
	// Message is the message value
	Message string `json:"message"`
}

// ExampleResponse returns an example LoginResponse for OpenAPI documentation
func (r *LoginResponse) ExampleResponse() any {
	return LoginResponse{
		Success:      true,
		TFAEnabled:   true,
		AccessToken:  "access_token",
		RefreshToken: "refresh_token",
		Session:      "session",
		TokenType:    "bearer",
		Message:      "Login successful",
	}
}

// Validate ensures the required fields are set on the LoginRequest request
func (r *LoginRequest) Validate() error {
	r.Username = strings.TrimSpace(r.Username)
	r.Password = strings.TrimSpace(r.Password)
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Reason != "" {
		reason, err := url.QueryUnescape(r.Reason)
		if err != nil {
			return err
		}

		r.Reason = reason
	}

	switch {
	case r.Username == "":
		return rout.NewMissingRequiredFieldError("username")
	case r.Password == "":
		return rout.NewMissingRequiredFieldError("password")
	}

	return nil
}

// AvailableAuthTypeResponse holds the response to AvailableAuthTypeLoginRequest
type AvailableAuthTypeResponse struct {
	// Reply is the reply value
	rout.Reply
	// Methods is the methods value
	Methods []enums.AuthProvider `json:"methods,omitempty"`
}

// ExampleResponse returns an example AvailableAuthTypeResponse for OpenAPI documentation
func (r *AvailableAuthTypeResponse) ExampleResponse() any {
	return AvailableAuthTypeResponse{
		Success: true,
		Methods: []enums.AuthProvider{enums.AuthProviderCredentials, enums.AuthProviderWebauthn},
	}
}

// AvailableAuthTypeLoginRequest holds the payload for checking the auth types available to a user
// passkeys? or both passkeys and credentials or just credentials
type AvailableAuthTypeLoginRequest struct {
	// Username is the username value
	Username string `json:"username" description:"The email address associated with the existing account" example:"jsnow@example.com"`
}

// Validate ensures the required fields are set on the AvailableAuthTypeLoginRequest request
func (r *AvailableAuthTypeLoginRequest) Validate() error {
	r.Username = strings.TrimSpace(r.Username)

	if r.Username == "" {
		return rout.NewMissingRequiredFieldError("username")
	}

	if _, err := mail.ParseAddress(r.Username); err != nil {
		return rout.InvalidField("username")
	}

	return nil
}

// ExampleSet returns the curated named examples published for LoginRequest in the OpenAPI spec
func (LoginRequest) ExampleSet() map[string]any {
	return map[string]any{
		"LoginSuccessRequest": LoginRequest{
			Username: "sfunky@theopenlane.io",
			Password: "mitb!",
		},
		"AvailableAuthTypeRequest": LoginRequest{
			Username: "sfunky@theopenlane.io",
		},
	}
}

// ExampleAvailableAuthTypeSuccessResponse is an example of a successful available auth methods check response for OpenAPI documentation
var ExampleAvailableAuthTypeSuccessResponse = AvailableAuthTypeResponse{
	Success: true,
	Methods: []enums.AuthProvider{
		enums.AuthProviderCredentials,
		enums.AuthProviderWebauthn,
	},
}

// ExampleSet returns the curated named examples published for LoginResponse in the OpenAPI spec
func (LoginResponse) ExampleSet() map[string]any {
	return map[string]any{
		"LoginSuccessResponse": LoginResponse{
			Reply: rout.Reply{
				Success: true,
			},
			TFAEnabled: true,
			AuthData: AuthData{
				AccessToken:  "access_token",
				RefreshToken: "refresh_token",
				Session:      "session",
				TokenType:    "bearer",
			},
		},
	}
}

// =========
// REFRESH
// =========

// RefreshRequest contains the refresh token used to obtain new access tokens
type RefreshRequest struct {
	// RefreshToken is the refresh_token value
	RefreshToken string `json:"refresh_token" description:"The token to be used to refresh the access token after expiration"`
}

// RefreshResponse contains new authentication tokens after successful refresh
type RefreshResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
	// AuthData is the authdata value
	AuthData
}

// ExampleResponse returns an example RefreshResponse for OpenAPI documentation
func (r *RefreshResponse) ExampleResponse() any {
	return RefreshResponse{
		Success:      true,
		Message:      "Token refreshed successfully",
		AccessToken:  "new_access_token",
		RefreshToken: "new_refresh_token",
		Session:      "session",
		TokenType:    "bearer",
	}
}

// Validate ensures the required fields are set on the RefreshRequest request
func (r *RefreshRequest) Validate() error {
	if r.RefreshToken == "" {
		return rout.NewMissingRequiredFieldError("refresh_token")
	}

	return nil
}

// ExampleSet returns the curated named examples published for RefreshRequest in the OpenAPI spec
func (RefreshRequest) ExampleSet() map[string]any {
	return map[string]any{
		"RefreshRequest": RefreshRequest{
			RefreshToken: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for RefreshResponse in the OpenAPI spec
func (RefreshResponse) ExampleSet() map[string]any {
	return map[string]any{
		"RefreshSuccessResponse": RefreshResponse{
			Reply:   rout.Reply{Success: true},
			Message: "success",
			AuthData: AuthData{
				AccessToken:  "access_token",
				RefreshToken: "refresh_token",
				Session:      "session",
				TokenType:    "bearer",
			},
		},
	}
}

// =========
// LOGOUT
// =========

// LogoutRequest optionally carries the refresh token to revoke when it is not supplied via cookie
type LogoutRequest struct {
	// RefreshToken is an optional refresh_token value for API clients that do not use cookies.
	RefreshToken string `json:"refresh_token,omitempty" description:"Optional refresh token to revoke when not provided via cookie"`
}

// LogoutResponse confirms the session and tokens were revoked
type LogoutResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// ExampleResponse returns an example LogoutResponse for OpenAPI documentation
func (r *LogoutResponse) ExampleResponse() any {
	return LogoutResponse{
		Success: true,
		Message: "logged out successfully",
	}
}

// Validate ensures the LogoutRequest is well formed; all fields are optional since tokens are
// normally read from cookies
func (r *LogoutRequest) Validate() error {
	return nil
}

// ExampleSet returns the curated named examples published for LogoutRequest in the OpenAPI spec
func (LogoutRequest) ExampleSet() map[string]any {
	return map[string]any{
		"LogoutRequest": LogoutRequest{
			RefreshToken: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for LogoutResponse in the OpenAPI spec
func (LogoutResponse) ExampleSet() map[string]any {
	return map[string]any{
		"LogoutSuccessResponse": LogoutResponse{
			Reply:   rout.Reply{Success: true},
			Message: "success",
		},
	}
}

// =========
// USERINFO
// =========

// UserInfoResponse contains user information for authenticated requests
type UserInfoResponse struct {
	// Reply is the reply value
	rout.Reply
	// ID is the id value
	ID string `json:"id" description:"The ID of the user" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// Email is the email value
	Email string `json:"email" description:"The email address of the user" example:"jsnow@example.com"`
	// FirstName is the first_name value
	FirstName string `json:"first_name,omitempty" description:"The first name of the user" example:"Jon"`
	// LastName is the last_name value
	LastName string `json:"last_name,omitempty" description:"The last name of the user" example:"Snow"`
	// DisplayName is the display_name value
	DisplayName string `json:"display_name,omitempty" description:"The display name of the user" example:"Jon Snow"`
	// AvatarRemoteURL is the avatar_remote_url value
	AvatarRemoteURL *string `json:"avatar_remote_url,omitempty" description:"URL of the user's remote avatar" example:"https://example.com/avatar.jpg"`
	// LastSeen is the last_seen value
	LastSeen *string `json:"last_seen,omitempty" description:"The time the user was last seen" example:"2023-01-01T00:00:00Z"`
	// Role is the role value
	Role string `json:"role,omitempty" description:"The user's role" example:"ADMIN"`
	// Sub is the sub value
	Sub string `json:"sub" description:"The subject of the user JWT" example:"user123"`
}

// ExampleUserInfoSuccessResponse is an example of a successful userinfo response for OpenAPI documentation
var ExampleUserInfoSuccessResponse = UserInfoResponse{
	Success:         true,
	ID:              "01J4EXD5MM60CX4YNYN0DEE3Y1",
	Email:           "jsnow@example.com",
	FirstName:       "Jon",
	LastName:        "Snow",
	DisplayName:     "Jon Snow",
	AvatarRemoteURL: new("https://example.com/avatar.jpg"),
	LastSeen:        new("2023-01-01T00:00:00Z"),
	Role:            "ADMIN",
	Sub:             "user123",
}

// =========
// REGISTER
// =========

// RegisterRequest contains user registration information for creating new accounts
type RegisterRequest struct {
	// FirstName is the first_name value
	FirstName string `json:"first_name,omitempty" description:"The first name of the user" example:"Jon"`
	// LastName is the last_name value
	LastName string `json:"last_name,omitempty" description:"The last name of the user" example:"Snow"`
	// Email is the email value
	Email string `json:"email,omitempty" description:"The email address of the user" example:"jsnow@example.com"`
	// Password is the password value
	Password string `json:"password,omitempty" description:"The password to be used for authentication after registration" example:"Wint3rIsC0ming123!"`
	// Token is the token value
	Token *string `json:"token" description:"A newly invited user can use this to join a org as at the same time they are creating their account"`
}

// RegisterResponse contains authentication tokens and user information after successful registration
type RegisterResponse struct {
	// Reply is the reply value
	rout.Reply
	// ID is the user_id value
	ID string `json:"user_id" description:"The ID of the user that was created" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// Email is the email value
	Email string `json:"email" description:"The email address of the user" example:"jsnow@example.com"`
	// Message is the message value
	Message string `json:"message"`
	// Token is the token value
	Token string `json:"token,omitempty" exclude:"true"` // only used for requests against local development, excluded from OpenAPI documentation
}

// ExampleResponse returns an example RegisterResponse for OpenAPI documentation
func (r *RegisterResponse) ExampleResponse() any {
	return RegisterResponse{
		Success: true,
		ID:      exampleULID("user"),
		Email:   "jsnow@example.com",
		Message: "User registered successfully",
	}
}

// Validate ensures the required fields are set on the RegisterRequest request
func (r *RegisterRequest) Validate() error {
	r.FirstName = strings.TrimSpace(r.FirstName)
	r.LastName = strings.TrimSpace(r.LastName)
	r.Email = strings.TrimSpace(r.Email)
	r.Password = strings.TrimSpace(r.Password)

	if r.Token != nil {
		invitationToken := strings.TrimSpace(*r.Token)
		r.Token = &invitationToken
	}

	// Required for all requests
	switch {
	case r.Email == "":
		return rout.MissingField("email")
	case r.Password == "":
		return rout.MissingField("password")
	case passwd.Strength(r.Password) < passwd.Moderate:
		return rout.ErrPasswordTooWeak
	}

	return nil
}

// ExampleSet returns the curated named examples published for RegisterRequest in the OpenAPI spec
func (RegisterRequest) ExampleSet() map[string]any {
	return map[string]any{
		"RegisterSuccessRequest": RegisterRequest{
			FirstName: "Sarah",
			LastName:  "Funk",
			Email:     "sfunky@theopenlane.io",
			Password:  "mitb!",
			Token:     new("invite_token_example"),
		},
	}
}

// ExampleSet returns the curated named examples published for RegisterResponse in the OpenAPI spec
func (RegisterResponse) ExampleSet() map[string]any {
	return map[string]any{
		"RegisterSuccessResponse": RegisterResponse{
			Reply:   rout.Reply{Success: true},
			ID:      "1234",
			Email:   "",
			Message: "Welcome to Openlane!",
		},
	}
}

// =========
// SWITCH ORGANIZATION
// =========

// SwitchOrganizationRequest contains the target organization ID being switched to for the /switch endpoint
type SwitchOrganizationRequest struct {
	// TargetOrganizationID is the target_organization_id value
	TargetOrganizationID string `json:"target_organization_id" description:"The ID of the organization to switch to" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
}

// SwitchOrganizationResponse holds the new authentication and session information for the user for the new organization
type SwitchOrganizationResponse struct {
	// Reply is the reply value
	rout.Reply
	// AuthData is the authdata value
	AuthData
	AuthSecurityRequirements
	// NeedsTFA is the needs_tfa value
	NeedsTFA bool `json:"needs_tfa,omitempty"`
	// RedirectURI is the redirect_uri value
	RedirectURI string `json:"redirect_uri,omitempty"`
}

// ExampleResponse returns an example SwitchOrganizationResponse for OpenAPI documentation
func (r *SwitchOrganizationResponse) ExampleResponse() any {
	return SwitchOrganizationResponse{
		Success:      true,
		AccessToken:  "new_access_token",
		RefreshToken: "new_refresh_token",
		Session:      "new_session",
		TokenType:    "bearer",
	}
}

// Validate ensures the required fields are set on the SwitchOrganizationRequest request
func (r *SwitchOrganizationRequest) Validate() error {
	if r.TargetOrganizationID == "" {
		return rout.NewMissingRequiredFieldError("target_organization_id")
	}

	return nil
}

// ExampleSet returns the curated named examples published for SwitchOrganizationRequest in the OpenAPI spec
func (SwitchOrganizationRequest) ExampleSet() map[string]any {
	return map[string]any{
		"SwitchSuccessRequest": SwitchOrganizationRequest{
			TargetOrganizationID: exampleULID("organization"),
		},
	}
}

// ExampleSet returns the curated named examples published for SwitchOrganizationResponse in the OpenAPI spec
func (SwitchOrganizationResponse) ExampleSet() map[string]any {
	return map[string]any{
		"SwitchSuccessResponse": SwitchOrganizationResponse{
			Reply: rout.Reply{
				Success: true,
			},
			AuthData: AuthData{
				AccessToken:  "access_token",
				RefreshToken: "refresh_token",
				Session:      "session",
				TokenType:    "bearer",
			},
		},
	}
}

// =========
// VERIFY EMAIL
// =========

// VerifyRequest contains email verification token
type VerifyRequest struct {
	// Token is the token value
	Token string `query:"token" description:"The token to be used to verify the email address, token is sent via email"`
}

// VerifyResponse holds the fields that are sent on a response to the `/verify` endpoint
type VerifyResponse struct {
	// Reply is the reply value
	rout.Reply
	// ID is the user_id value
	ID string `json:"user_id" description:"The ID of the user that was created" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// Email is the email value
	Email string `json:"email" description:"The email address of the user" example:"jsnow@example.com"`
	// Message is the message value
	Message string `json:"message,omitempty"`
	// AuthData is the authdata value
	AuthData
	AuthSecurityRequirements
}

// ExampleResponse returns an example VerifyResponse for OpenAPI documentation
func (r *VerifyResponse) ExampleResponse() any {
	return VerifyResponse{
		Success:      true,
		ID:           exampleULID("user"),
		Email:        "jsnow@example.com",
		Message:      "Email verified successfully",
		AccessToken:  "access_token",
		RefreshToken: "refresh_token",
		Session:      "session",
		TokenType:    "bearer",
	}
}

// Validate ensures the required fields are set on the VerifyRequest request
func (r *VerifyRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// ExampleSet returns the curated named examples published for VerifyRequest in the OpenAPI spec
func (VerifyRequest) ExampleSet() map[string]any {
	return map[string]any{
		"VerifySuccessRequest": VerifyRequest{
			Token: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for VerifyResponse in the OpenAPI spec
func (VerifyResponse) ExampleSet() map[string]any {
	return map[string]any{
		"VerifySuccessResponse": VerifyResponse{
			Reply: rout.Reply{
				Success: true,
			},
			ID:      exampleULID("user_alt"),
			Email:   "gregor.clegane@theopenlane.io",
			Message: "Email has been verified",
			AuthData: AuthData{
				AccessToken:  "access_token",
				RefreshToken: "refresh_token",
				Session:      "session",
				TokenType:    "bearer",
			},
		},
	}
}

// =========
// FILEDOWNLOAD
// =========

type File = storagetypes.File

type FileDownload struct {
	// ID is the id value
	ID string `param:"id" description:"the file ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the token value
	Token string `query:"token" description:"The token to be used to verify the email address, token is sent via email"`
}

// Validate ensures the required fields are set on the VerifyRequest request
func (r *FileDownload) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// ExampleVerifySuccessRequest is an example of a successful verify request for OpenAPI documentation
var ExampleFileDownloadRequest = FileDownload{
	Token: "token",
}

// =========
// SHARELINK
// =========

// Reasons a share link download is refused, reported by the `/share/:id/consume` endpoint
const (
	// ShareLinkConsumeReasonRevoked means the share link was revoked
	ShareLinkConsumeReasonRevoked = "revoked"
	// ShareLinkConsumeReasonExpired means the share link is past its expiry
	ShareLinkConsumeReasonExpired = "expired"
	// ShareLinkConsumeReasonExhausted means the share link has no downloads left
	ShareLinkConsumeReasonExhausted = "exhausted"
	// ShareLinkConsumeReasonUnknownFile means the file is not part of the share link
	ShareLinkConsumeReasonUnknownFile = "unknown_file"
	// ShareLinkConsumeReasonVerificationRequired means the recipient has not verified their email for the share link
	ShareLinkConsumeReasonVerificationRequired = "verification_required"
	// ShareLinkConsumeReasonSessionRequired means the share link requires a session and no usable credential was presented
	ShareLinkConsumeReasonSessionRequired = "session_required"
	// ShareLinkConsumeReasonForbidden means the presented credential is not allowed to download through the share link
	ShareLinkConsumeReasonForbidden = "forbidden"
)

// ShareLinkResolveRequest contains the fields of a request to the `/share/:id/resolve` endpoint describing a share link
type ShareLinkResolveRequest struct {
	// ID is the share link ID in the path
	ID string `param:"id" json:"-" description:"the share link ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the share token from the share URL
	Token string `json:"token" description:"the share token from the share URL" example:"token"`
	// VerifiedToken is the share-verified token returned by the verify endpoint, required to list the files of a recipient-bound share link
	VerifiedToken string `json:"verified_token,omitempty" description:"the share-verified token returned by the verify endpoint, required to list the files of a recipient-bound share link"`
}

// Validate ensures the required fields are set on the ShareLinkResolveRequest
func (r *ShareLinkResolveRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// ExampleShareLinkResolveRequest is an example of a share link resolve request for OpenAPI documentation
var ExampleShareLinkResolveRequest = ShareLinkResolveRequest{
	Token: "token",
}

// ShareLinkResolveFile describes one file listed on a response to the `/share/:id/resolve` endpoint
type ShareLinkResolveFile struct {
	// ID is the file ID
	ID string `json:"id" description:"the file ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Name is the file name provided at upload
	Name string `json:"name" description:"the file name provided at upload" example:"report.pdf"`
	// ContentType is the detected content type of the file
	ContentType string `json:"content_type" description:"the detected content type of the file" example:"application/pdf"`
}

// ShareLinkResolveResponse holds the fields that are sent on a response to the `/share/:id/resolve` endpoint
type ShareLinkResolveResponse struct {
	// Name is the display name of the share link, empty when unnamed
	Name string `json:"name" description:"the display name of the share link"`
	// Organization is the display name of the organization owning the share link
	Organization string `json:"organization" description:"the display name of the organization owning the share link"`
	// ExpiresAt is when the share link stops serving downloads
	ExpiresAt time.Time `json:"expires_at" description:"when the share link stops serving downloads"`
	// LandingPage reports whether the share URL opens the landing page instead of serving the file directly
	LandingPage bool `json:"landing_page" description:"whether the share URL opens the landing page instead of serving the file directly"`
	// RecipientBound reports whether a recipient must verify their email before downloading
	RecipientBound bool `json:"recipient_bound" description:"whether a recipient must verify their email before downloading"`
	// Files are the files the share link grants downloads of, empty for a recipient-bound share link until the recipient has verified
	Files []ShareLinkResolveFile `json:"files" description:"the files the share link grants downloads of, empty for a recipient-bound share link until the recipient has verified"`
	// Message is the message the share link shows its recipients
	Message string `json:"message,omitempty" description:"the message the share link shows its recipients"`
	// Logo contains the logo URLs of the organization owning the share link
	Logo AssessmentLogo `json:"logo,omitzero" description:"the logo URLs of the organization owning the share link"`
	// Branding contains the brand colors and font of the organization owning the share link
	Branding ShareLinkBranding `json:"branding,omitzero" description:"the brand colors and font of the organization owning the share link"`
}

// ShareLinkBranding holds the organization brand settings the share page is styled with, each empty when unset
type ShareLinkBranding struct {
	// PrimaryColor is the primary brand color as a hex value
	PrimaryColor string `json:"primary_color,omitempty" description:"the primary brand color as a hex value" example:"#0F62FE"`
	// BackgroundColor is the page background color as a hex value
	BackgroundColor string `json:"background_color,omitempty" description:"the page background color as a hex value"`
	// TextColor is the text color as a hex value
	TextColor string `json:"text_color,omitempty" description:"the text color as a hex value"`
	// FontFamily is the font family the page text is set in
	FontFamily string `json:"font_family,omitempty" description:"the font family the page text is set in"`
	// RemoveBranding is whether the share page hides the Openlane branding
	RemoveBranding bool `json:"remove_branding,omitempty" description:"whether the share page hides the Openlane branding"`
}

// ExampleResponse returns an example ShareLinkResolveResponse for OpenAPI documentation
func (r *ShareLinkResolveResponse) ExampleResponse() any {
	return ShareLinkResolveResponse{
		Name:         "Audit evidence",
		Organization: "Acme Corp",
		ExpiresAt:    exampleTime(time.Hour),
		Files:        []ShareLinkResolveFile{{ID: "01J4HMNDSZCCQBTY93BF9CBF5D", Name: "report.pdf", ContentType: "application/pdf"}},
		Message:      "The reports you asked for are attached",
		Logo:         AssessmentLogo{LogoRemoteURL: "https://example.com/logo.png"},
		Branding:     ShareLinkBranding{PrimaryColor: "#0F62FE"},
	}
}

// ShareLinkGoneResponse holds the fields that are sent on a 410 response to the `/share/:id/resolve` endpoint
type ShareLinkGoneResponse struct {
	// Reason explains why the share link is no longer usable: revoked, expired, or exhausted
	Reason string `json:"reason" description:"why the share link is no longer usable: revoked, expired, or exhausted" example:"expired"`
	// LandingPage is whether the share URL opens the landing page instead of serving the file directly
	LandingPage bool `json:"landing_page" description:"whether the share URL opens the landing page instead of serving the file directly"`
}

// ShareLinkCodeRequest contains the fields of a request to the `/share/:id/code` endpoint asking for a verification
// code to be emailed to the recipient of a share link
type ShareLinkCodeRequest struct {
	// ID is the share link ID in the path
	ID string `param:"id" json:"-" description:"the share link ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the share token from the share URL
	Token string `json:"token" description:"the share token from the share URL" example:"token"`
	// Email is the address claiming to be the recipient of the share link
	Email string `json:"email" description:"the email address claiming to be the share link recipient" example:"recipient@example.com"`
}

// Validate ensures the required fields are set on the ShareLinkCodeRequest
func (r *ShareLinkCodeRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	return nil
}

// ExampleShareLinkCodeRequest is an example of a share link code request for OpenAPI documentation
var ExampleShareLinkCodeRequest = ShareLinkCodeRequest{
	Token: "token",
	Email: "recipient@example.com",
}

// ShareLinkVerifyRequest contains the fields of a request to the `/share/:id/verify` endpoint presenting the
// verification code emailed to the recipient of a share link
type ShareLinkVerifyRequest struct {
	// ID is the share link ID in the path
	ID string `param:"id" json:"-" description:"the share link ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the share token from the share URL
	Token string `json:"token" description:"the share token from the share URL" example:"token"`
	// Email is the address the code was sent to
	Email string `json:"email" description:"the email address the verification code was sent to" example:"recipient@example.com"`
	// Code is the verification code from the email
	Code string `json:"code" description:"the verification code from the email" example:"123456"`
}

// Validate ensures the required fields are set on the ShareLinkVerifyRequest
func (r *ShareLinkVerifyRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	if r.Code == "" {
		return rout.NewMissingRequiredFieldError("code")
	}

	return nil
}

// ExampleShareLinkVerifyRequest is an example of a share link verify request for OpenAPI documentation
var ExampleShareLinkVerifyRequest = ShareLinkVerifyRequest{
	Token: "token",
	Email: "recipient@example.com",
	Code:  "123456",
}

// ShareLinkVerifyResponse holds the fields that are sent on a response to the `/share/:id/verify` endpoint
type ShareLinkVerifyResponse struct {
	// Token is the share-verified token proving the recipient verified their email
	Token string `json:"token" description:"the share-verified token proving the recipient verified their email"`
}

// ExampleResponse returns an example ShareLinkVerifyResponse for OpenAPI documentation
func (r *ShareLinkVerifyResponse) ExampleResponse() any {
	return ShareLinkVerifyResponse{Token: "token"}
}

// ShareLinkConsumeRequest contains the fields of a request to the `/share/:id/consume` endpoint recording a download
// through a share link
type ShareLinkConsumeRequest struct {
	// ID is the share link ID in the path
	ID string `param:"id" json:"-" description:"the share link ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the share token from the share URL
	Token string `json:"token" description:"the share token from the share URL" example:"token"`
	// FileID is the file being downloaded
	FileID string `json:"file_id" description:"the file being downloaded" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// VerifiedToken is the share-verified token returned by the verify endpoint, required for recipient-bound share links
	VerifiedToken string `json:"verified_token,omitempty" description:"the share-verified token returned by the verify endpoint, required for recipient-bound share links"`
	// IP is the client address the download is served to
	IP string `json:"ip_address" description:"the client address the download is served to" example:"203.0.113.10"`
	// UserAgent is the client user agent the download is served to
	UserAgent string `json:"user_agent" description:"the client user agent the download is served to" example:"Mozilla/5.0"`
}

// Validate ensures the required fields are set on the ShareLinkConsumeRequest
func (r *ShareLinkConsumeRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	if r.FileID == "" {
		return rout.NewMissingRequiredFieldError("file_id")
	}

	return nil
}

// ExampleShareLinkConsumeRequest is an example of a share link consume request for OpenAPI documentation
var ExampleShareLinkConsumeRequest = ShareLinkConsumeRequest{
	Token:     "token",
	FileID:    "01J4HMNDSZCCQBTY93BF9CBF5D",
	IP:        "203.0.113.10",
	UserAgent: "Mozilla/5.0",
}

// ShareLinkConsumeFile names the stored object served for an allowed download through a share link
type ShareLinkConsumeFile struct {
	// Key is the object key of the file
	Key string `json:"key" description:"the object key of the file" example:"org/object/report.pdf"`
	// ContentType is the detected content type of the file
	ContentType string `json:"content_type" description:"the detected content type of the file" example:"application/pdf"`
	// FileName is the file name provided at upload
	FileName string `json:"file_name" description:"the file name provided at upload" example:"report.pdf"`
}

// ShareLinkConsumeResponse holds the fields that are sent on a response to the `/share/:id/consume` endpoint
type ShareLinkConsumeResponse struct {
	// Allowed reports whether the download may be served
	Allowed bool `json:"allowed" description:"whether the download may be served"`
	// Reason explains a refused download: revoked, expired, exhausted, unknown_file, verification_required, session_required, or forbidden
	Reason string `json:"reason" description:"why the download was refused: revoked, expired, exhausted, unknown_file, verification_required, session_required, or forbidden" example:"exhausted"`
	// File is the stored object to serve, present only when the download is allowed
	File *ShareLinkConsumeFile `json:"file,omitempty" description:"the stored object to serve, present only when the download is allowed"`
}

// ExampleResponse returns an example ShareLinkConsumeResponse for OpenAPI documentation
func (r *ShareLinkConsumeResponse) ExampleResponse() any {
	return ShareLinkConsumeResponse{
		Allowed: true,
		File:    &ShareLinkConsumeFile{Key: "org/object/report.pdf", ContentType: "application/pdf", FileName: "report.pdf"},
	}
}

// FileAuthorizeRequest contains the fields of a request to the `/share/:id/authorize` endpoint asking whether the
// session on the request may be served a file
type FileAuthorizeRequest struct {
	// ID is the file ID in the path
	ID string `param:"id" json:"-" description:"the file ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// Token is the file access token from the file URL
	Token string `json:"token" description:"the file access token from the file URL" example:"token"`
}

// Validate ensures the required fields are set on the FileAuthorizeRequest
func (r *FileAuthorizeRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// ExampleFileAuthorizeRequest is an example of a file authorize request for OpenAPI documentation
var ExampleFileAuthorizeRequest = FileAuthorizeRequest{
	Token: "token",
}

// FileAuthorizeResponse holds the fields that are sent on a response to the `/share/:id/authorize` endpoint, naming
// the stored object to serve
type FileAuthorizeResponse struct {
	// Key is the object key of the file
	Key string `json:"key" description:"the object key of the file" example:"org/object/report.pdf"`
	// ContentType is the detected content type of the file
	ContentType string `json:"content_type" description:"the detected content type of the file" example:"application/pdf"`
	// FileName is the file name provided at upload
	FileName string `json:"file_name" description:"the file name provided at upload" example:"report.pdf"`
}

// ExampleResponse returns an example FileAuthorizeResponse for OpenAPI documentation
func (r *FileAuthorizeResponse) ExampleResponse() any {
	return FileAuthorizeResponse{Key: "org/object/report.pdf", ContentType: "application/pdf", FileName: "report.pdf"}
}

// UploadFilesResponse holds the fields that are sent on a response to the `/upload` endpoint
type FileDownloadResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
	// File is the file value
	File File `json:"file" description:"The files that were uploaded"`
}

// ExampleResponse returns an example UploadFilesResponse for OpenAPI documentation
func (r *FileDownloadResponse) ExampleResponse() any {
	return FileDownloadResponse{
		Success: true,
		Message: "Files uploaded successfully",
		File:    File{OriginalName: "example1.pdf"}, //nolint:mnd
	}
}

// =========
// RESEND EMAIL
// =========

// ResendRequest contains fields for a resend email verification request to the `/resend` endpoint
type ResendRequest struct {
	// Email is the email value
	Email string `json:"email" description:"The email address to resend the verification email to, must match the email address on the existing account"`
}

// ResendResponse holds the fields that are sent on a response to the `/resend` endpoint
type ResendResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message"`
}

// ExampleResponse returns an example ResendResponse for OpenAPI documentation
func (r *ResendResponse) ExampleResponse() any {
	return ResendResponse{
		Success: true,
		Message: "Verification email resent successfully",
	}
}

// Validate ensures the required fields are set on the ResendRequest request
func (r *ResendRequest) Validate() error {
	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	return nil
}

// ExampleSet returns the curated named examples published for ResendRequest in the OpenAPI spec
func (ResendRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ResendEmailSuccessRequest": ResendRequest{
			Email: "cercei.lannister@theopenlane.io",
		},
	}
}

// ExampleSet returns the curated named examples published for ResendResponse in the OpenAPI spec;
// the reply is shared by the resend email and resend questionnaire endpoints
func (ResendResponse) ExampleSet() map[string]any {
	return map[string]any{
		"ResendEmailSuccessResponse": ResendResponse{
			Reply: rout.Reply{
				Success: true,
			},
			Message: "Email has been resent",
		},
		"ResendQuestionnaireResponse": ResendResponse{
			Reply: rout.Reply{
				Success: true,
			},
			Message: "If the email address is associated with an active assessment, a new authentication email has been sent",
		},
	}
}

// =========
// FORGOT PASSWORD
// =========

// ForgotPasswordRequest contains fields for a forgot password request
type ForgotPasswordRequest struct {
	// Email is the email value
	Email string `json:"email" description:"The email address associated with the account to send the password reset email to" example:"jsnow@example.com"`
}

// ForgotPasswordResponse contains fields for a forgot password response
type ForgotPasswordResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// ExampleResponse returns an example ForgotPasswordResponse for OpenAPI documentation
func (r *ForgotPasswordResponse) ExampleResponse() any {
	return ForgotPasswordResponse{
		Success: true,
		Message: "Password reset email sent successfully",
	}
}

// Validate ensures the required fields are set on the ForgotPasswordRequest request
func (r *ForgotPasswordRequest) Validate() error {
	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	return nil
}

// ExampleSet returns the curated named examples published for ForgotPasswordRequest in the OpenAPI spec
func (ForgotPasswordRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ForgotPasswordSuccessRequest": ForgotPasswordRequest{
			Email: "example@theopenlane.io",
		},
	}
}

// ExampleSet returns the curated named examples published for ForgotPasswordResponse in the OpenAPI spec
func (ForgotPasswordResponse) ExampleSet() map[string]any {
	return map[string]any{
		"ForgotPasswordSuccessResponse": ForgotPasswordResponse{
			Reply: rout.Reply{
				Success: true,
			},
			Message: "We've received your request to have the password associated with this email reset. Please check your email.",
		},
	}
}

// =========
// RESET PASSWORD
// =========

// ResetPasswordRequest contains user input required to reset a user's password using /password-reset endpoint
type ResetPasswordRequest struct {
	// Password is the password value
	Password string `json:"password" description:"The new password to be used for authentication"`
	// Token is the token value
	Token string `json:"token" description:"The token to be used to reset the password, token is sent via email"`
}

// ResetPasswordResponse is the response returned from a non-successful password reset request
// on success, no content is returned (204)
type ResetPasswordResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message"`
}

// ExampleResponse returns an example ResetPasswordResponse for OpenAPI documentation
func (r *ResetPasswordResponse) ExampleResponse() any {
	return ResetPasswordResponse{
		Success: true,
		Message: "Password reset successfully",
	}
}

// Validate ensures the required fields are set on the ResetPasswordRequest request
func (r *ResetPasswordRequest) Validate() error {
	r.Password = strings.TrimSpace(r.Password)

	switch {
	case r.Token == "":
		return rout.NewMissingRequiredFieldError("token")
	case r.Password == "":
		return rout.NewMissingRequiredFieldError("password")
	case passwd.Strength(r.Password) < passwd.Moderate:
		return rout.ErrPasswordTooWeak
	}

	return nil
}

// ExampleSet returns the curated named examples published for ResetPasswordRequest in the OpenAPI spec
func (ResetPasswordRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ResetPasswordSuccessRequest": ResetPasswordRequest{
			Password: "mitb!",
			Token:    "token",
		},
	}
}

// ExampleSet returns the curated named examples published for ResetPasswordResponse in the OpenAPI spec
func (ResetPasswordResponse) ExampleSet() map[string]any {
	return map[string]any{
		"ResetPasswordSuccessResponse": ResetPasswordResponse{
			Reply: rout.Reply{
				Success: true,
			},
			Message: "Password has been reset",
		},
	}
}

// =========
// WEBAUTHN
// =========

// WebauthnRegistrationRequest is the request to begin a webauthn login
type WebauthnRegistrationRequest struct {
	// Email is the email value
	Email string `json:"email" description:"The email address associated with the account" example:"jsnow@example.com"`
	// Name is the name value
	Name string `json:"name,omitempty" description:"The name of the user" example:"Jon Snow"`
}

func (r *WebauthnRegistrationRequest) Validate() error {
	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	return nil
}

// WebauthnBeginRegistrationResponse is the response to begin a webauthn login
// this includes the credential creation options and the session token
type WebauthnBeginRegistrationResponse struct {
	// Reply is the reply value
	Reply rout.Reply
	// CredentialCreation is the credentialcreation value
	*protocol.CredentialCreation
	// Session is the session value
	Session string `json:"session,omitempty"`
	// NeedsLogin is set when the user must confirm their own credentials to continue
	NeedsLogin bool `json:"needs_login,omitempty"`
}

// ExampleResponse returns an example WebauthnBeginRegistrationResponse for OpenAPI documentation
func (r *WebauthnBeginRegistrationResponse) ExampleResponse() any {
	return WebauthnBeginRegistrationResponse{
		Reply:   rout.Reply{Success: true},
		Session: "registration_session_example",
	}
}

var ExampleWebauthnBeginRegistrationRequest = WebauthnRegistrationRequest{
	Email: "sarahisthebest@sarahsthebest.com",
	Name:  "Sarah Funk",
}

var ExampleWebauthnBeginRegistrationResponse = WebauthnBeginRegistrationResponse{
	Reply: rout.Reply{Success: true},
	CredentialCreation: &protocol.CredentialCreation{
		Response: protocol.PublicKeyCredentialCreationOptions{
			RelyingParty: protocol.RelyingPartyEntity{
				CredentialEntity: protocol.CredentialEntity{
					Name: "Openlane",
				},
				ID: "theopenlane.io",
			},
			User: protocol.UserEntity{
				CredentialEntity: protocol.CredentialEntity{
					Name: "Sarah Funk",
				},
				DisplayName: "sarahfunk",
				ID:          []byte("user-id-12345"),
			},
			Challenge: protocol.URLEncodedBase64("cmFuZG9tLWNoYWxsZW5nZS1zdHJpbmc="),
			Timeout:   60000, //nolint:mnd
		}},
	Session: "example-session-id",
}

// WebauthnRegistrationFinishRequest is the request to finish webauthn registration
// This represents the credential creation response from the browser's WebAuthn API
type WebauthnRegistrationFinishRequest struct {
	// ID is the id value
	ID string `json:"id" description:"The credential ID"`
	// RawID is the rawId value
	RawID string `json:"rawId" description:"The raw credential ID"`
	// Type is the type value
	Type string `json:"type" description:"The credential type, should be 'public-key'"`
	// AuthenticatorAttachment is the authenticatorAttachment value
	AuthenticatorAttachment string `json:"authenticatorAttachment,omitempty" description:"How the authenticator is attached"`
	// ClientExtensionResults is the clientExtensionResults value
	ClientExtensionResults map[string]any `json:"clientExtensionResults,omitempty" description:"Extension results"`
	// Response is the response value
	Response struct {
		AttestationObject  string   `json:"attestationObject" description:"The attestation object"`
		ClientDataJSON     string   `json:"clientDataJSON" description:"The client data JSON"`
		PublicKey          string   `json:"publicKey,omitempty" description:"The public key"`
		PublicKeyAlgorithm int      `json:"publicKeyAlgorithm,omitempty" description:"The public key algorithm"`
		Transports         []string `json:"transports,omitempty" description:"Available transports"`
		AuthenticatorData  string   `json:"authenticatorData,omitempty" description:"The authenticator data"`
	} `json:"response" description:"The authenticator response"`
}

// ExampleWebauthnRegistrationFinishRequest is an example WebAuthn registration finish request for OpenAPI documentation
var ExampleWebauthnRegistrationFinishRequest = WebauthnRegistrationFinishRequest{
	ID:                      "JBqvfKoo_U-McTi9NxkpDTncmL2Lg6fczz6PD7WesCHQPg",
	RawID:                   "JBqvfKoo_U-McTi9NxkpDTncmL2Lg6fczz6PD7WesCHQPg",
	Type:                    "public-key",
	AuthenticatorAttachment: "platform",
	ClientExtensionResults:  map[string]any{},
	Response: struct {
		AttestationObject  string   `json:"attestationObject" description:"The attestation object"`
		ClientDataJSON     string   `json:"clientDataJSON" description:"The client data JSON"`
		PublicKey          string   `json:"publicKey,omitempty" description:"The public key"`
		PublicKeyAlgorithm int      `json:"publicKeyAlgorithm,omitempty" description:"The public key algorithm"`
		Transports         []string `json:"transports,omitempty" description:"Available transports"`
		AuthenticatorData  string   `json:"authenticatorData,omitempty" description:"The authenticator data"`
	}{
		AttestationObject:  "o2NmbXRkbm9uZWdhdHRTdG10oGhhdXRoRGF0YVimSZYN5YgOjGh0NBcPZHZgW4_krrmihjLHmVzzuoMdl2NdAAAAALraVWanqkAfvZZFYZpVEg0AIiQar3yqKP1PjHE4vTcZKQ053Ji9i4On3M8-jw-1nrAh0D6lAQIDJiABIVggldWfMY_HYjHCZuSgBcDj-Zqcnipy1SJVNlhvmZBxvpciWCDh1UJNz9Uyr6jqeQhApJ3krQCvDNoeXaH0ffa9KapYdw",
		ClientDataJSON:     "eyJ0eXBlIjoid2ViYXV0aG4uY3JlYXRlIiwiY2hhbGxlbmdlIjoiTWZlN1l6aS0zUU9rMDM4VHh3dVVvaTBaaURIZEdaOGlGNVhXc09UTTVnbyIsIm9yaWdpbiI6Imh0dHA6Ly9sb2NhbGhvc3Q6MzAwMSIsImNyb3NzT3JpZ2luIjpmYWxzZX0",
		PublicKey:          "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEldWfMY_HYjHCZuSgBcDj-Zqcnipy1SJVNlhvmZBxvpfh1UJNz9Uyr6jqeQhApJ3krQCvDNoeXaH0ffa9KapYdw",
		PublicKeyAlgorithm: -7,
		Transports:         []string{"internal", "hybrid"},
		AuthenticatorData:  "SZYN5YgOjGh0NBcPZHZgW4_krrmihjLHmVzzuoMdl2NdAAAAALraVWanqkAfvZZFYZpVEg0AIiQar3yqKP1PjHE4vTcZKQ053Ji9i4On3M8-jw-1nrAh0D6lAQIDJiABIVggldWfMY_HYjHCZuSgBcDj-Zqcnipy1SJVNlhvmZBxvpciWCDh1UJNz9Uyr6jqeQhApJ3krQCvDNoeXaH0ffa9KapYdw",
	},
}

// WebauthnRegistrationResponse is the response after a successful webauthn registration
type WebauthnRegistrationResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// ExampleResponse returns an example WebauthnRegistrationResponse for OpenAPI documentation
func (r *WebauthnRegistrationResponse) ExampleResponse() any {
	return WebauthnRegistrationResponse{
		Success: true,
		Message: "WebAuthn registration successful",
	}
}

// WebauthnLoginRequest is the request to begin a webauthn login
type WebauthnLoginRequest struct {
	// Email is the email value
	Email string `json:"email,omitempty" description:"The email address associated with the account" example:"jsnow@example.com"`
}

// ExampleWebauthnLoginRequest is an example WebAuthn login request for OpenAPI documentation
var ExampleWebauthnLoginRequest = WebauthnLoginRequest{
	Email: "",
}

// Validate ensures the required fields are set on the WebauthnLoginRequest request
func (r *WebauthnLoginRequest) Validate() error {
	// email is not required so there is not validation required here
	return nil
}

// WebauthnBeginLoginResponse is the response to begin a webauthn login
// this includes the credential assertion options and the session token
type WebauthnBeginLoginResponse struct {
	// Reply is the reply value
	Reply rout.Reply
	// CredentialAssertion is the credentialassertion value
	*protocol.CredentialAssertion
	// Session is the session value
	Session string `json:"session,omitempty"`
}

// WebauthnLoginFinishRequest is the request to finish webauthn login
// This represents the credential assertion response from the browser's WebAuthn API
type WebauthnLoginFinishRequest struct {
	// ID is the id value
	ID string `json:"id" description:"The credential ID"`
	// RawID is the rawId value
	RawID string `json:"rawId" description:"The raw credential ID"`
	// Type is the type value
	Type string `json:"type" description:"The credential type, should be 'public-key'"`
	// AuthenticatorAttachment is the authenticatorAttachment value
	AuthenticatorAttachment string `json:"authenticatorAttachment,omitempty" description:"How the authenticator is attached"`
	// ClientExtensionResults is the clientExtensionResults value
	ClientExtensionResults map[string]any `json:"clientExtensionResults,omitempty" description:"Extension results"`
	// Response is the response value
	Response struct {
		AuthenticatorData string `json:"authenticatorData" description:"The authenticator data"`
		ClientDataJSON    string `json:"clientDataJSON" description:"The client data JSON"`
		Signature         string `json:"signature" description:"The assertion signature"`
		UserHandle        string `json:"userHandle,omitempty" description:"The user handle"`
	} `json:"response" description:"The authenticator response"`
}

// WebauthnLoginResponse is the response after a successful webauthn login
type WebauthnLoginResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
	// AuthData is the authdata value
	AuthData
}

// ExampleResponse returns an example WebauthnBeginLoginResponse for OpenAPI documentation
func (r *WebauthnBeginLoginResponse) ExampleResponse() any {
	return WebauthnBeginLoginResponse{
		Reply:   rout.Reply{Success: true},
		Session: "session123",
	}
}

// ExampleWebauthnBeginLoginResponse is an example WebAuthn begin login response for OpenAPI documentation
var ExampleWebauthnBeginLoginResponse = WebauthnBeginLoginResponse{
	Reply:   rout.Reply{Success: true},
	Session: "session123",
}

// ExampleResponse returns an example WebauthnLoginResponse for OpenAPI documentation
func (r *WebauthnLoginResponse) ExampleResponse() any {
	return WebauthnLoginResponse{
		Success:      true,
		Message:      "Authentication successful",
		AccessToken:  "access_token_here",
		RefreshToken: "refresh_token_here",
	}
}

// ExampleWebauthnLoginFinishRequest is an example WebAuthn login finish request for OpenAPI documentation
var ExampleWebauthnLoginFinishRequest = WebauthnLoginFinishRequest{
	ID:                      "JBqvfKoo_U-McTi9NxkpDTncmL2Lg6fczz6PD7WesCHQPg",
	RawID:                   "JBqvfKoo_U-McTi9NxkpDTncmL2Lg6fczz6PD7WesCHQPg",
	Type:                    "public-key",
	AuthenticatorAttachment: "platform",
	ClientExtensionResults:  map[string]any{},
	Response: struct {
		AuthenticatorData string `json:"authenticatorData" description:"The authenticator data"`
		ClientDataJSON    string `json:"clientDataJSON" description:"The client data JSON"`
		Signature         string `json:"signature" description:"The assertion signature"`
		UserHandle        string `json:"userHandle,omitempty" description:"The user handle"`
	}{
		AuthenticatorData: "SZYN5YgOjGh0NBcPZHZgW4_krrmihjLHmVzzuoMdl2NdAAAAALraVWanqkAfvZZFYZpVEg0AIiQar3yqKP1PjHE4vTcZKQ053Ji9i4On3M8-jw-1nrAh0D6lAQIDJiABIVggldWfMY_HYjHCZuSgBcDj-Zqcnipy1SJVNlhvmZBxvpciWCDh1UJNz9Uyr6jqeQhApJ3krQCvDNoeXaH0ffa9KapYdw",
		ClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uZ2V0IiwiY2hhbGxlbmdlIjoiTWZlN1l6aS0zUU9rMDM4VHh3dVVvaTBaaURIZEdaOGlGNVhXc09UTTVnbyIsIm9yaWdpbiI6Imh0dHA6Ly9sb2NhbGhvc3Q6MzAwMSIsImNyb3NzT3JpZ2luIjpmYWxzZX0",
		Signature:         "MEUCIQDKIueQAhZmGtPTmzp7QQRjZU_XLUqHdGj3QKRMOxRNbwIgF1hkJJ5y7cA3RGZe9x4n9vXq_L9x8eR1r9cE4w1uJ_A",
		UserHandle:        "dXNlci1pZC0xMjM0NQ",
	},
}

// ExampleWebauthnLoginResponse is an example WebAuthn login response for OpenAPI documentation
var ExampleWebauthnLoginResponse = WebauthnLoginResponse{
	Success:      true,
	Message:      "Authentication successful",
	AccessToken:  "access_token_here",
	RefreshToken: "refresh_token_here",
}

// ExampleWebauthnRegistrationResponse is an example WebAuthn registration response for OpenAPI documentation
var ExampleWebauthnRegistrationResponse = WebauthnRegistrationResponse{
	Success: true,
	Message: "Registration successful",
}

// =========
// SUBSCRIBER VERIFY
// =========

// VerifySubscribeRequest contains subscription verification information
type VerifySubscribeRequest struct {
	// Token is the token value
	Token string `query:"token" description:"The token to be used to verify the subscription, token is sent via email"`
}

// VerifySubscribeResponse holds the fields that are sent on a response to the `/subscribe/verify` endpoint
type VerifySubscribeResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// Validate ensures the required fields are set on the VerifySubscribeRequest request
func (r *VerifySubscribeRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// BindsQueryParams opts this request into query-param binding on any HTTP method
func (r *VerifySubscribeRequest) BindsQueryParams() bool { return true }

// ExampleSet returns the curated named examples published for VerifySubscribeRequest in the OpenAPI spec
func (VerifySubscribeRequest) ExampleSet() map[string]any {
	return map[string]any{
		"VerifySubscriptionSuccessRequest": VerifySubscribeRequest{
			Token: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for VerifySubscribeResponse in the OpenAPI spec
func (VerifySubscribeResponse) ExampleSet() map[string]any {
	return map[string]any{
		"VerifySubscriptionResponse": VerifySubscribeResponse{
			Reply:   rout.Reply{Success: true},
			Message: "Subscription confirmed, looking forward to sending you updates!",
		},
	}
}

// =========
// SUBSCRIBER UNSUBSCRIBE
// =========

// UnsubscribeRequest contains the token used to unsubscribe from communications
type UnsubscribeRequest struct {
	// Token is the token value
	Token string `query:"token" description:"The token to be used to unsubscribe, token is sent via email"`
}

// UnsubscribeResponse holds the fields that are sent on a response to the `/unsubscribe` endpoint
type UnsubscribeResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// Validate ensures the required fields are set on the UnsubscribeRequest request
func (r *UnsubscribeRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// BindsQueryParams opts this request into query-param binding on any HTTP method
func (r *UnsubscribeRequest) BindsQueryParams() bool { return true }

// ExampleSet returns the curated named examples published for UnsubscribeRequest in the OpenAPI spec
func (UnsubscribeRequest) ExampleSet() map[string]any {
	return map[string]any{
		"UnsubscribeRequest": UnsubscribeRequest{
			Token: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for UnsubscribeResponse in the OpenAPI spec
func (UnsubscribeResponse) ExampleSet() map[string]any {
	return map[string]any{
		"UnsubscribeResponse": UnsubscribeResponse{
			Reply:   rout.Reply{Success: true},
			Message: "You have been unsubscribed and will no longer receive updates.",
		},
	}
}

// =========
// ORGANIZATION INVITE
// =========

// JoinRequest names the organization the signed in user asks to join
type JoinRequest struct {
	// OrganizationID is the organization the user asks to join
	OrganizationID string `json:"organization_id" description:"The ID of the organization to ask to join" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
}

// Validate ensures the required fields are set on the JoinRequest
func (r *JoinRequest) Validate() error {
	if r.OrganizationID == "" {
		return rout.NewMissingRequiredFieldError("organization_id")
	}

	return nil
}

// ExampleSet returns the curated named examples published for JoinRequest in the OpenAPI spec
func (JoinRequest) ExampleSet() map[string]any {
	return map[string]any{
		"JoinRequestSuccessRequest": JoinRequest{
			OrganizationID: exampleULID("organization"),
		},
	}
}

// JoinRequestResponse is returned once a request to join is recorded and awaiting approval
type JoinRequestResponse struct {
	// Reply is the reply value
	rout.Reply
	AuthSecurityRequirements
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// ExampleResponse returns an example JoinRequestResponse for OpenAPI documentation
func (r *JoinRequestResponse) ExampleResponse() any {
	return JoinRequestResponse{
		Reply:   rout.Reply{Success: true},
		Message: "Your request to join is awaiting approval",
	}
}

// JoinableOrganization is an organization the signed in user may ask to join
type JoinableOrganization struct {
	// ID is the organization ID
	ID string `json:"id" description:"The ID of the organization" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// DisplayName is the organization's display name
	DisplayName string `json:"display_name" description:"The display name of the organization"`
	// Requested reports whether the user already has a pending request or invitation
	Requested bool `json:"requested" description:"Whether a request or invitation is already pending for the user"`
}

// JoinableOrganizationsResponse lists the organizations the signed in user may ask to join
type JoinableOrganizationsResponse struct {
	// Reply is the reply value
	rout.Reply
	AuthSecurityRequirements
	// Organizations are the organizations accepting requests from the user's email domain
	Organizations []JoinableOrganization `json:"organizations"`
}

// ExampleResponse returns an example JoinableOrganizationsResponse for OpenAPI documentation
func (r *JoinableOrganizationsResponse) ExampleResponse() any {
	return JoinableOrganizationsResponse{
		Reply: rout.Reply{Success: true},
		Organizations: []JoinableOrganization{{
			ID:          exampleULID("organization"),
			DisplayName: "Acme Corp",
		}},
	}
}

// InviteRequest contains invitation token for organization membership
type InviteRequest struct {
	// Token is the token value
	Token string `query:"token" description:"The token to be used to accept the invitation, token is sent via email"`
}

// InviteResponse holds the fields that are sent on a response to an accepted invitation
type InviteResponse struct {
	// Reply is the reply value
	rout.Reply
	// ID is the user_id value
	ID string `json:"user_id" description:"The ID of the user that was created" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// Email is the email value
	Email string `json:"email" description:"The email address of the user" example:"jsnow@example.com"`
	// Message is the message value
	Message string `json:"message"`
	// JoinedOrgID is the joined_org_id value
	JoinedOrgID string `json:"joined_org_id" description:"The ID of the organization the user joined" example:"01JJFVMGENQS9ZG3GVA50QVX5E"`
	// Role is the role value
	Role string `json:"role" description:"The role the user has in the organization" example:"admin"`
	// AuthData is the authdata value
	AuthData
	AuthSecurityRequirements
}

// ExampleResponse returns an example InviteResponse for OpenAPI documentation
func (r *InviteResponse) ExampleResponse() any {
	return InviteResponse{
		Success:      true,
		ID:           exampleULID("user"),
		Email:        "jsnow@example.com",
		Message:      "Invitation accepted successfully",
		JoinedOrgID:  exampleULID("joined_org"),
		Role:         "admin",
		AccessToken:  "access_token",
		RefreshToken: "refresh_token",
		Session:      "session",
		TokenType:    "bearer",
	}
}

// Validate ensures the required fields are set on the InviteRequest request
func (r *InviteRequest) Validate() error {
	if r.Token == "" {
		return rout.NewMissingRequiredFieldError("token")
	}

	return nil
}

// ExampleSet returns the curated named examples published for InviteRequest in the OpenAPI spec
func (InviteRequest) ExampleSet() map[string]any {
	return map[string]any{
		"InviteRequest": InviteRequest{
			Token: "token",
		},
	}
}

// ExampleSet returns the curated named examples published for InviteResponse in the OpenAPI spec
func (InviteResponse) ExampleSet() map[string]any {
	return map[string]any{
		"InviteResponse": InviteResponse{
			Reply:       rout.Reply{Success: true},
			ID:          "1234",
			Email:       "",
			JoinedOrgID: "1234",
			Role:        "admin",
			Message:     "Welcome to your new organization!",
			AuthData: AuthData{
				AccessToken:  "access_token",
				RefreshToken: "refresh_token",
				Session:      "session",
				TokenType:    "bearer",
			},
		},
	}
}

// =========
// OAUTH
// =========

// OauthTokenRequest to authenticate an oauth user with the Server
type OauthTokenRequest struct {
	// Name is the name value
	Name string `json:"name" description:"The name of the user" example:"Jon Snow"`
	// Email is the email value
	Email string `json:"email" description:"The email address of the user" example:"jsnow@example.com"`
	// AuthProvider is the authProvider value
	AuthProvider string `json:"authProvider" description:"The provider used to authenticate the user, e.g. google, github, etc." example:"google"`
	// ExternalUserID is the externalUserId value
	ExternalUserID string `json:"externalUserId" description:"The ID of the user from the external provider" example:"1234567890"`
	// ExternalUserName is the externalUserName value
	ExternalUserName string `json:"externalUserName" description:"The username of the user from the external provider" example:"jsnow"`
	// ClientToken is the clientToken value
	ClientToken string `json:"clientToken" description:"The token provided by the external provider"`
	// Image is the image value
	Image string `json:"image,omitempty" description:"The image URL of the user from the external provider"`
	// OrgID is the org_id value
	OrgID string `json:"org_id,omitempty" description:"the organization id for the sso connection"`
}

// ExampleOauthTokenRequest is an example OAuth token request for OpenAPI documentation
var ExampleOauthTokenRequest = OauthTokenRequest{
	Name:             "Jon Snow",
	Email:            "jsnow@example.com",
	AuthProvider:     "google",
	ExternalUserID:   "1234567890",
	ExternalUserName: "jsnow",
	ClientToken:      "example-client-token-12345",
	Image:            "https://example.com/avatar.jpg",
}

// =========
// ACCOUNT/ACCESS
// =========

// AccountAccessRequest contains organization ID for checking access permissions
type AccountAccessRequest struct {
	// ObjectID is the object_id value
	ObjectID string `json:"object_id" description:"The ID of the object to check access for" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// ObjectType is the object_type value
	ObjectType string `json:"object_type" description:"The type of object to check access for, e.g. organization, program, procedure, etc" example:"organization"`
	// Relation is the relation value
	Relation string `json:"relation" description:"The relation to check access for, e.g. can_view, can_edit" example:"can_view"`
	// SubjectType is the subject_type value
	SubjectType string `json:"subject_type,omitempty" description:"The type of subject to check access for, e.g. service, user" example:"user"`
}

// AccountAccessResponse holds the fields that are sent on a response to the `/account/access` endpoint
type AccountAccessResponse struct {
	// Reply is the reply value
	rout.Reply
	// Allowed is the allowed value
	Allowed bool `json:"allowed"`
}

// ExampleResponse returns an example AccountAccessResponse for OpenAPI documentation
func (r *AccountAccessResponse) ExampleResponse() any {
	return AccountAccessResponse{
		Success: true,
		Allowed: true,
	}
}

// Validate ensures the required fields are set on the AccountAccessRequest
func (r *AccountAccessRequest) Validate() error {
	if r.ObjectID == "" {
		return rout.NewMissingRequiredFieldError("object_id")
	}

	if r.ObjectType == "" {
		return rout.NewMissingRequiredFieldError("object_type")
	}

	if r.Relation == "" {
		return rout.NewMissingRequiredFieldError("relation")
	}

	// Default to user if not set, only when using an API token should this be overwritten and set to service
	if r.SubjectType == "" {
		r.SubjectType = "user"
	}

	return nil
}

// ExampleSet returns the curated named examples published for AccountAccessRequest in the OpenAPI spec
func (AccountAccessRequest) ExampleSet() map[string]any {
	return map[string]any{
		"AccountAccessRequest": AccountAccessRequest{
			Relation:   "can_view",
			ObjectType: "organization",
			ObjectID:   "01J4EXD5MM60CX4YNYN0DEE3Y1",
		},
	}
}

// ExampleAccountAccessResponse is an example of a successful `/account/access` response for OpenAPI documentation
var ExampleAccountAccessResponse = AccountAccessResponse{
	Success: true,
	Allowed: true,
}

// =========
// ACCOUNT/ROLES
// =========

// AccountRolesRequest contains object IDs for retrieving roles associated with them
type AccountRolesRequest struct {
	// @deprecated use ObjectIDs instead, may be removed in a future release
	ObjectID string `json:"object_id,omitempty" description:" @deprecated use ObjectIDs instead. The ID of the object to check roles for" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// ObjectIDs is the object_ids value
	ObjectIDs []string `json:"object_ids,omitempty" description:"The IDs of the object to check roles for, can be used to check multiple ids in one request"` // example:"["01J4EXD5MM60CX4YNYN0DEE3Y1", "01J4EXD5MM60CX4YNYN0DEE3Y2"]"
	// ObjectType is the object_type value
	ObjectType string `json:"object_type" description:"The type of object to check roles for, e.g. organization, program, procedure, etc" example:"organization"`
	// SubjectType is the subject_type value
	SubjectType string `json:"subject_type,omitempty" description:"The type of subject to check roles for, e.g. service, user" example:"user"`
	// Relations is the relations value
	Relations []string `json:"relations,omitempty" description:"The relations to check roles for, e.g. can_view, can_edit"`
}

// AccountRolesResponse holds the fields that are sent on a response to the `/account/roles` endpoint
type AccountRolesResponse struct {
	// Reply is the reply value
	rout.Reply
	// Roles is a list of roles the user has for the specified object(s)
	// @deprecated use ObjectRoles instead, may be removed in a future release
	Roles []string `json:"roles" description:" @deprecated use ObjectRoles instead. A list of roles the subject has for the specified object"`
	// ObjectRoles is a map of object IDs to the roles the user has for each object ID
	ObjectRoles map[string][]string `json:"object_roles,omitempty" description:"A map of object IDs to the roles the subject has for each object ID"`
}

// ExampleResponse returns an example AccountRolesResponse for OpenAPI documentation
func (r *AccountRolesResponse) ExampleResponse() any {
	return AccountRolesResponse{
		Success: true,
		Roles:   []string{"admin", "member"},
	}
}

// Validate ensures the required fields are set on the AccountAccessRequest
func (r *AccountRolesRequest) Validate() error {
	if r.ObjectID == "" && len(r.ObjectIDs) == 0 {
		return rout.NewMissingRequiredFieldError("object_id")
	}

	if r.ObjectType == "" {
		return rout.NewMissingRequiredFieldError("object_type")
	}

	// Default to user if not set, only when using an API token should this be overwritten and set to service
	if r.SubjectType == "" {
		r.SubjectType = "user"
	}

	return nil
}

// ExampleSet returns the curated named examples published for AccountRolesRequest in the OpenAPI spec
func (AccountRolesRequest) ExampleSet() map[string]any {
	return map[string]any{
		"AccountRolesRequest": AccountRolesRequest{
			ObjectType: "organization",
			ObjectID:   "01J4EXD5MM60CX4YNYN0DEE3Y1",
		},
	}
}

// ExampleAccountRolesResponse is an example of a successful `/account/roles` response for OpenAPI documentation
var ExampleAccountRolesResponse = AccountRolesResponse{
	Success: true,
	Roles:   []string{"can_view", "can_edit", "audit_log_viewer"},
}

// =========
// ACCOUNT/ROLES/ORGANIZATION
// =========

// AccountRolesOrganizationRequest contains organization ID for retrieving organization-specific roles
type AccountRolesOrganizationRequest struct {
	// ID is the id value
	ID string `param:"id" description:"The ID of the organization to check roles for" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// AccountRolesOrganizationResponse holds the fields that are sent on a response to the `/account/roles/organization` endpoint
type AccountRolesOrganizationResponse struct {
	// Reply is the reply value
	rout.Reply
	// Roles is the roles value
	Roles []string `json:"roles" description:"The roles the user has in the organization, e.g. can_view, can_edit"`
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id" description:"The ID of the organization the user has roles in" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// ExampleResponse returns an example AccountRolesOrganizationResponse for OpenAPI documentation
func (r *AccountRolesOrganizationResponse) ExampleResponse() any {
	return AccountRolesOrganizationResponse{
		Success:        true,
		Roles:          []string{"can_view", "can_edit"},
		OrganizationID: exampleULID("organization"),
	}
}

// Validate ensures the required fields are set on the AccountRolesOrganizationRequest
func (r *AccountRolesOrganizationRequest) Validate() error {
	// ID is optional - if empty, handler will get it from auth context
	return nil
}

// ExampleSet returns the curated named examples published for AccountRolesOrganizationRequest in the OpenAPI spec
func (AccountRolesOrganizationRequest) ExampleSet() map[string]any {
	return map[string]any{
		"AccountRolesOrganizationRequest": AccountRolesOrganizationRequest{
			ID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// ExampleSet returns the curated named examples published for AccountRolesOrganizationResponse in the OpenAPI spec
func (AccountRolesOrganizationResponse) ExampleSet() map[string]any {
	return map[string]any{
		"AccountRolesOrganizationResponse": AccountRolesOrganizationResponse{
			Reply:          rout.Reply{Success: true},
			Roles:          []string{"can_view", "can_edit", "audit_log_viewer"},
			OrganizationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// =========
// ACCOUNT/FEATURES
// =========

// AccountFeaturesRequest contains organization ID for retrieving available features
type AccountFeaturesRequest struct {
	// ID is the id value
	ID string `param:"id" description:"The ID of the organization to check roles for" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// AccountFeaturesResponse holds the fields that are sent on a response to the `/account/features` endpoint
type AccountFeaturesResponse struct {
	// Reply is the reply value
	rout.Reply
	// Features is the features value
	Features []string `json:"features" description:"The features the user has access to in the organization, e.g. policy-and-procedure-module, compliance-module"`
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id" description:"The ID of the organization the user has features in" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// ExampleResponse returns an example AccountFeaturesResponse for OpenAPI documentation
func (r *AccountFeaturesResponse) ExampleResponse() any {
	return AccountFeaturesResponse{
		Success:        true,
		Features:       []string{"policy-and-procedure-module", "compliance-module"},
		OrganizationID: exampleULID("organization"),
	}
}

// Validate ensures the required fields are set on the AccountFeaturesRequest
func (r *AccountFeaturesRequest) Validate() error {
	// ID is optional - if empty, handler will get it from auth context
	return nil
}

// ExampleSet returns the curated named examples published for AccountFeaturesRequest in the OpenAPI spec
func (AccountFeaturesRequest) ExampleSet() map[string]any {
	return map[string]any{
		"AccountFeaturesRequest": AccountFeaturesRequest{
			ID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// ExampleSet returns the curated named examples published for AccountFeaturesResponse in the OpenAPI spec
func (AccountFeaturesResponse) ExampleSet() map[string]any {
	return map[string]any{
		"AccountFeaturesResponse": AccountFeaturesResponse{
			Reply: rout.Reply{Success: true},
			Features: []string{
				"policy-and-procedure-module",
				"centralized-audit-documentation",
				"risk-management",
				"compliance-module",
			},
			OrganizationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// =========
// FILES
// =========

// UploadFilesRequest contains file upload data and metadata
type UploadFilesRequest struct {
	// UploadFile is the uploadfile value
	UploadFile multipart.FileHeader `form:"uploadFile" description:"The file to be uploaded"`
}

// UploadFilesResponse holds the fields that are sent on a response to the `/upload` endpoint
type UploadFilesResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message,omitempty"`
	// FileCount is the file_count value
	FileCount int64 `json:"file_count,omitempty" description:"The number of files uploaded"`
	// Files is the files value
	Files []File `json:"files,omitempty" description:"The files that were uploaded"`
}

// ExampleResponse returns an example UploadFilesResponse for OpenAPI documentation
func (r *UploadFilesResponse) ExampleResponse() any {
	return UploadFilesResponse{
		Success:   true,
		Message:   "Files uploaded successfully",
		FileCount: 2, //nolint:mnd
		Files: []File{
			{OriginalName: "example1.pdf"}, //nolint:mnd
			{OriginalName: "example2.jpg"}, //nolint:mnd
		},
	}
}

// ExampleUploadFileRequest is an example of a successful upload request for OpenAPI documentation
var ExampleUploadFileRequest = UploadFilesRequest{
	UploadFile: multipart.FileHeader{
		Filename: "file.txt",
		Size:     1024, //nolint:mnd
		Header: textproto.MIMEHeader{
			"Content-Type": []string{"text/plain"},
		},
	},
}

// ExampleUploadFilesSuccessResponse is an example of a successful upload response for OpenAPI documentation
var ExampleUploadFilesSuccessResponse = UploadFilesResponse{
	Success:   true,
	Message:   "file(s) uploaded successfully",
	FileCount: 1,
	Files: []File{
		{
			ID:           "1234",
			OriginalName: "file.txt",
			MD5:          []byte("1234"),
			CreatedAt:    exampleTime(-time.Hour),
			UpdatedAt:    exampleTime(0),
		},
	},
}

// =========
// TFA VALIDATION
// =========

// TFARequest holds the payload for verifying the 2fa code (/2fa/validate)
type TFARequest struct {
	// TOTPCode is the totp_code value
	TOTPCode string `json:"totp_code,omitempty" description:"The TOTP code to validate, always takes precedence over recovery code" example:"113371"`
	// RecoveryCode is the recovery_code value
	RecoveryCode string `json:"recovery_code,omitempty" description:"The recovery code to validate, only used if TOTP code is not provided" example:"8VM7AL91"`
}

// TFAResponse holds the response to TFARequest
type TFAResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message"`
}

// ExampleResponse returns an example TFAResponse for OpenAPI documentation
func (r *TFAResponse) ExampleResponse() any {
	return TFAResponse{
		Success: true,
		Message: "Two-factor authentication validated successfully",
	}
}

// Validate ensures the required fields are set on the TFARequest request
func (r *TFARequest) Validate() error {
	if r.TOTPCode == "" && r.RecoveryCode == "" {
		return rout.NewMissingRequiredFieldError("totp_code")
	}

	return nil
}

// ExampleLoginSuccessRequest is an example of a successful tfa validation request for OpenAPI documentation
var ExampleTFASuccessRequest = TFARequest{
	TOTPCode: "113371",
}

// ExampleLoginSuccessResponse is an example of a successful tfa validation response for OpenAPI documentation
var ExampleTFASSuccessResponse = TFAResponse{
	Success: true,
}

// =========
// EXAMPLECSV REQUEST
// =========

// ExampleCSVRequest holds the payload for serving example CSV files
type ExampleCSVRequest struct {
	// Filename is the filename value
	Filename string `json:"filename" description:"the file name to check for" example:"actionplan"`
}

// Validate ensures the required fields are set on the ExampleCSVRequest request
func (r *ExampleCSVRequest) Validate() error {
	if r.Filename == "" {
		return rout.NewMissingRequiredFieldError("filename")
	}

	return nil
}

// ExampleLoginSuccessRequest is an example of a successful tfa validation request for OpenAPI documentation
var ExampleExampleCSVRequest = ExampleCSVRequest{
	Filename: "actionplan",
}

// =========
// SSO
// =========

// WebfingerRequest represents the query parameters accepted by the
// `/.well-known/webfinger` endpoint
//
// The `resource` field must be provided and should be prefixed with
// `org:` for organization lookups or `acct:` for user lookups
type WebfingerRequest struct {
	// Resource is the resource value
	Resource string `query:"resource" description:"resource identifier prefixed with org: or acct:" example:"acct:meowmeow@kitties.com"`
}

// Validate ensures a valid resource was provided on the WebfingerRequest
func (r *WebfingerRequest) Validate() error {
	r.Resource = strings.TrimSpace(r.Resource)
	switch {
	case r.Resource == "":
		return rout.NewMissingRequiredFieldError("resource")
	case !strings.HasPrefix(r.Resource, "org:") && !strings.HasPrefix(r.Resource, "acct:"):
		return rout.InvalidField("resource")
	}

	return nil
}

// ExampleWebfingerRequest is an example request for OpenAPI documentation
var ExampleWebfingerRequest = WebfingerRequest{
	Resource: "acct:sarah@funkyhous.info",
}

// SSOLoginRequest holds the query parameters for initiating an SSO login flow
type SSOLoginRequest struct {
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id" query:"organization_id" description:"organization id" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// ReturnURL is the return value
	ReturnURL string `json:"return" query:"return" description:"return url after authentication" example:"https://app.mitb.com"`
}

// Validate ensures the required fields are set on the SSOLoginRequest
func (r *SSOLoginRequest) Validate() error {
	r.OrganizationID = strings.TrimSpace(r.OrganizationID)
	r.ReturnURL = strings.TrimSpace(r.ReturnURL)

	if r.OrganizationID == "" {
		return rout.NewMissingRequiredFieldError("organization_id")
	}

	return nil
}

// ExampleSSOLoginRequest is an example request for OpenAPI documentation
var ExampleSSOLoginRequest = SSOLoginRequest{
	OrganizationID: exampleULID("organization"),
	ReturnURL:      "https://app.sitb.com",
}

// SSOCallbackRequest holds the query parameters for completing the SSO login flow
type SSOCallbackRequest struct {
	// Code is the code value
	Code string `json:"code" query:"code" description:"authorization code" example:"abc"`
	// State is the state value
	State string `json:"state" query:"state" description:"state value" example:"state123"`
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id" query:"organization_id" description:"organization id" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
}

// Validate ensures the required fields are set on the SSOCallbackRequest
func (r *SSOCallbackRequest) Validate() error {
	r.Code = strings.TrimSpace(r.Code)
	r.OrganizationID = strings.TrimSpace(r.OrganizationID)

	switch {
	case r.Code == "":
		return rout.NewMissingRequiredFieldError("code")
	case r.State == "":
		return rout.NewMissingRequiredFieldError("state")
	case r.OrganizationID == "":
		return rout.NewMissingRequiredFieldError("organization_id")
	}

	return nil
}

// ExampleSSOCallbackRequest is an example request for OpenAPI documentation
var ExampleSSOCallbackRequest = SSOCallbackRequest{
	Code:           "code",
	State:          "state",
	OrganizationID: exampleULID("organization"),
}

// SSOInitiateRequest holds the path parameters for the public, shareable SSO initiation endpoint
type SSOInitiateRequest struct {
	// SlugName is the organization slug used to resolve which organization's SSO flow to start
	SlugName string `param:"slug_name" description:"the organization slug" example:"acme"`
}

// Validate ensures the required fields are set on the SSOInitiateRequest
func (r *SSOInitiateRequest) Validate() error {
	r.SlugName = strings.TrimSpace(r.SlugName)

	if r.SlugName == "" {
		return rout.NewMissingRequiredFieldError("slug_name")
	}

	return nil
}

// ExampleSet returns the curated named examples published for SSOInitiateRequest in the OpenAPI spec
func (SSOInitiateRequest) ExampleSet() map[string]any {
	return map[string]any{
		"SSOInitiateRequest": SSOInitiateRequest{
			SlugName: "acme",
		},
	}
}

// SSOStatusRequest is the request to check if SSO login is enforced for an organization
type SSOStatusRequest struct {
	// Resource is the resource value
	Resource string `query:"resource" description:"organization or user email to check" example:"org:01J4EXD5MM60CX4YNYN0DEE3Y1"`
}

// Validate ensures the required fields are set on the SSOStatusRequest request
func (r *SSOStatusRequest) Validate() error {
	if r.Resource == "" {
		return rout.NewMissingRequiredFieldError("resource")
	}

	return nil
}

// SSOLoginResponse is the response for the SSO login
type SSOLoginResponse struct {
	// Reply is the reply value
	rout.Reply
	// RedirectURI is the redirect_uri value
	RedirectURI string `json:"redirect_uri,omitempty"`
}

// SSOStatusResponse is the response for SSOStatusRequest
type SSOStatusResponse struct {
	// Reply is the reply value
	rout.Reply
	// Enforced is the enforced value
	Enforced bool `json:"enforced"`
	// Provider is the provider value
	Provider enums.SSOProvider `json:"provider,omitempty"`
	// DiscoveryURL is the discovery_url value
	DiscoveryURL string `json:"discovery_url,omitempty"`
	// SAMLSignInURL is the saml_signin_url value
	SAMLSignInURL string `json:"saml_signin_url,omitempty"`
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id,omitempty"`
	// OrgTFAEnforced is the tfa_enforced value
	OrgTFAEnforced bool `json:"tfa_enforced"`
	// UserTFAEnabled is the user_tfa_enabled value
	UserTFAEnabled bool `json:"user_tfa_enabled,omitempty"`
	// IsOrgOwner is the is_org_owner value
	IsOrgOwner bool `json:"is_org_owner,omitempty"`
}

// ExampleResponse returns an example SSOStatusResponse for OpenAPI documentation
func (r *SSOStatusResponse) ExampleResponse() any {
	return SSOStatusResponse{
		Success:        true,
		Enforced:       true,
		Provider:       enums.SSOProviderOkta,
		DiscoveryURL:   "https://accounts.example.com/.well-known/openid_configuration",
		SAMLSignInURL:  "https://accounts.example.com/saml/signin",
		OrganizationID: exampleULID("organization"),
		OrgTFAEnforced: true,
		UserTFAEnabled: false,
	}
}

// ExampleSSOStatusRequest is an example request for OpenAPI documentation
var ExampleSSOStatusRequest = SSOStatusRequest{
	Resource: "acct:mitb@theopenlane.io",
}

// ExampleSSOStatusResponse is an example response for OpenAPI documentation
var ExampleSSOStatusResponse = SSOStatusResponse{
	Success:        true,
	Enforced:       true,
	Provider:       enums.SSOProviderOkta,
	DiscoveryURL:   "https://id.example.com/.well-known/openid-configuration",
	SAMLSignInURL:  "https://id.example.com/saml/signin",
	OrganizationID: exampleULID("organization_alt"),
	OrgTFAEnforced: true,
	UserTFAEnabled: false,
}

// SSOTokenAuthorizeRequest is the request for authorizing a token for SSO use
// with an organization
type SSOTokenAuthorizeRequest struct {
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id" query:"organization_id" description:"organization id" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
	// TokenID is the token_id value
	TokenID string `json:"token_id" query:"token_id" description:"token id to authorize" example:"01JJFVMGENQS9ZG3GVA50QVX5E"`
	// TokenType is the token_type value
	TokenType string `json:"token_type" query:"token_type" description:"token type: api, personal, or oauth" example:"api"`
}

// Validate ensures required fields are set on the SSOTokenAuthorizeRequest
func (r *SSOTokenAuthorizeRequest) Validate() error {
	r.OrganizationID = strings.TrimSpace(r.OrganizationID)
	r.TokenID = strings.TrimSpace(r.TokenID)
	r.TokenType = strings.TrimSpace(r.TokenType)

	switch {
	case r.OrganizationID == "":
		return rout.NewMissingRequiredFieldError("organization_id")
	case r.TokenID == "":
		return rout.NewMissingRequiredFieldError("token_id")
	case r.TokenType == "":
		return rout.NewMissingRequiredFieldError("token_type")
	}

	return nil
}

// SSOTokenAuthorizeResponse is returned when a token has been successfully
// authorized for SSO
type SSOTokenAuthorizeResponse struct {
	// Reply is the reply value
	rout.Reply
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id"`
	// TokenID is the token_id value
	TokenID string `json:"token_id"`
	// Message is the message value
	Message string `json:"message,omitempty"`
}

// ExampleResponse returns an example SSOTokenAuthorizeResponse for OpenAPI documentation
func (r *SSOTokenAuthorizeResponse) ExampleResponse() any {
	return SSOTokenAuthorizeResponse{
		Success:        true,
		OrganizationID: exampleULID("organization"),
		TokenID:        exampleULID("token"),
		Message:        "Token authorized successfully",
	}
}

// ExampleSSOTokenAuthorizeRequest is an example request for OpenAPI documentation
var ExampleSSOTokenAuthorizeRequest = SSOTokenAuthorizeRequest{
	OrganizationID: exampleULID("organization"),
	TokenID:        exampleULID("token"),
	TokenType:      "api",
}

// ExampleSSOTokenAuthorizeResponse is an example response for OpenAPI documentation
var ExampleSSOTokenAuthorizeResponse = SSOTokenAuthorizeResponse{
	Success:        true,
	OrganizationID: exampleULID("organization"),
	TokenID:        exampleULID("token"),
	Message:        "success",
}

// CreateTrustCenterAnonymousJWTResponse is the response to a request to create a trust center anonymous JWT
type CreateTrustCenterAnonymousJWTResponse struct {
	// AuthData is the authdata value
	AuthData
}

// ExampleResponse returns an example CreateTrustCenterAnonymousJWTResponse for OpenAPI documentation
func (r *CreateTrustCenterAnonymousJWTResponse) ExampleResponse() any {
	return CreateTrustCenterAnonymousJWTResponse{
		AccessToken: "anonymous_jwt_token",
		TokenType:   "bearer",
	}
}

// ExampleCreateTrustCenterAnonymousJWTResponse is an example trust center anonymous JWT response for OpenAPI documentation
var ExampleCreateTrustCenterAnonymousJWTResponse = CreateTrustCenterAnonymousJWTResponse{
	AccessToken:  "access_token_here",
	RefreshToken: "refresh_token_here",
}

// AccessGrantTokenReply is the response to creating an access grant API token
type AccessGrantTokenReply struct {
	// Reply is the reply value
	rout.Reply
	// AccessToken is the token, shown once
	AccessToken string `json:"access_token"`
	// TokenType is the token type, always Bearer
	TokenType string `json:"token_type"`
	// ExpiresAt is when the token stops giving access
	ExpiresAt time.Time `json:"expires_at"`
}

// ExampleResponse returns an example AccessGrantTokenReply for OpenAPI documentation
func (r *AccessGrantTokenReply) ExampleResponse() any {
	return ExampleAccessGrantTokenReply
}

// ExampleAccessGrantTokenReply is an example access grant API token for OpenAPI documentation
var ExampleAccessGrantTokenReply = AccessGrantTokenReply{
	Reply:       rout.Reply{Success: true},
	AccessToken: "tola_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0", //nolint:gosec
	TokenType:   "Bearer",
	ExpiresAt:   exampleTime(365 * 24 * time.Hour), //nolint:mnd
}

// AccessRecordRequest asks for a link to the requester access record
type AccessRecordRequest struct {
	// Email is the address the link is sent to
	Email string `json:"email" description:"The email address to send the record of its own access to" example:"jsnow@example.gov"`
}

// Validate ensures the required fields are set on the AccessRecordRequest
func (r *AccessRecordRequest) Validate() error {
	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	return nil
}

// AccessRecordRequestReply is the response to every accepted AccessRecordRequest
type AccessRecordRequestReply struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message"`
}

// ExampleResponse returns an example AccessRecordRequestReply for OpenAPI documentation
func (r *AccessRecordRequestReply) ExampleResponse() any {
	return ExampleAccessRecordRequestReply
}

// ExampleAccessRecordRequestReply is an example reply to an access record request for OpenAPI documentation
var ExampleAccessRecordRequestReply = AccessRecordRequestReply{
	Reply:   rout.Reply{Success: true},
	Message: "If this trust center holds a record of access for the email address, a link to download it has been sent",
}

// AccessRecordEvent is one access served to the record owner
type AccessRecordEvent struct {
	// OccurredAt is when the access was served
	OccurredAt time.Time `json:"occurred_at"`
	// Action is the action taken
	Action string `json:"action"`
	// ResourceType is the type of content served
	ResourceType string `json:"resource_type,omitempty"`
	// ResourceID is the id of the content served
	ResourceID string `json:"resource_id,omitempty"`
	// ResourcePath is the request path
	ResourcePath string `json:"resource_path,omitempty"`
	// FileID is the file downloaded
	FileID string `json:"file_id,omitempty"`
	// Host is the host the request arrived on
	Host string `json:"host,omitempty"`
	// IPAddress is the client address
	IPAddress string `json:"ip_address,omitempty"`
	// UserAgent is the client user agent
	UserAgent string `json:"user_agent,omitempty"`
}

// AccessRecordReply is the access record of one email address, most recent first
type AccessRecordReply struct {
	// Reply is the reply value
	rout.Reply
	// Email is the address the record belongs to
	Email string `json:"email"`
	// TrustCenterID is the trust center that served the access
	TrustCenterID string `json:"trust_center_id"`
	// Since is the start of the period the record covers
	Since time.Time `json:"since"`
	// Events are the accesses in that period
	Events []AccessRecordEvent `json:"events"`
}

// ExampleResponse returns an example AccessRecordReply for OpenAPI documentation
func (r *AccessRecordReply) ExampleResponse() any {
	return ExampleAccessRecordReply
}

// ExampleAccessRecordReply is an example access record for OpenAPI documentation
var ExampleAccessRecordReply = AccessRecordReply{
	Reply:         rout.Reply{Success: true},
	Email:         "jsnow@example.gov",
	TrustCenterID: exampleULID("trust_center"),
	Since:         exampleTime(-180 * 24 * time.Hour), //nolint:mnd
	Events: []AccessRecordEvent{
		{
			OccurredAt:   exampleTime(-time.Hour),
			Action:       "DOWNLOAD",
			ResourceType: "document",
			ResourceID:   exampleULID("trust_center_doc"),
			ResourcePath: "/api/documents/" + exampleULID("trust_center_doc") + "/download",
			FileID:       exampleULID("file"),
			Host:         "trust.example.com",
			IPAddress:    "203.0.113.7",
			UserAgent:    "curl/8.7.1",
		},
	},
}

// AssessmentLogo returns the logo setting configuration for an org
type AssessmentLogo struct {
	// LogoRemoteURL is the remote URL of the organization's logo
	LogoRemoteURL string `json:"logo_remote_url,omitempty"`
	// LogoURL is the presigned URL of the organization's uploaded logo file
	LogoURL string `json:"logo_url,omitempty"`
}

// GetQuestionnaireResponse is the response containing the questionnaire template's JSON configuration
type GetQuestionnaireResponse struct {
	// Jsonconfig is the jsonconfig value
	Jsonconfig map[string]any `json:"jsonconfig,omitempty"`
	// UISchema is the uischema value
	UISchema map[string]any `json:"uischema,omitempty"`
	// SavedData is the previously saved draft data, if any.
	SavedData map[string]any `json:"saved_data,omitempty"`
	// RemoveBranding is used to configure if the Openlane branding on the rendered questionnaire page
	RemoveBranding bool `json:"remove_branding,omitempty"`
	// Logo contains organization logo URLs for the questionnaire
	Logo AssessmentLogo `json:"logo,omitzero"`
}

// ExampleResponse returns an example GetQuestionnaireResponse for OpenAPI documentation
func (r *GetQuestionnaireResponse) ExampleResponse() any {
	return GetQuestionnaireResponse{
		Jsonconfig: map[string]any{
			"title":       "Sample Questionnaire",
			"description": "A sample questionnaire template",
			"questions": []map[string]any{
				{
					"id":       "q1",
					"question": "Sample question",
					"type":     "text",
				},
			},
		},
	}
}

// ExampleSet returns the curated named examples published for GetQuestionnaireResponse in the OpenAPI spec
func (GetQuestionnaireResponse) ExampleSet() map[string]any {
	return map[string]any{
		"GetQuestionnaireResponse": GetQuestionnaireResponse{
			Jsonconfig: map[string]any{
				"title":       "Sample Questionnaire",
				"description": "A sample questionnaire template",
			},
		},
	}
}

// SubmitQuestionnaireRequest is the request to submit questionnaire response data
type SubmitQuestionnaireRequest struct {
	// AssessmentID is the assessment_id value
	AssessmentID string `json:"assessment_id,omitempty"`
	// Data is the data value
	Data map[string]any `json:"data" binding:"required"`
	// IsDraft when true saves partial progress without completing the questionnaire.
	IsDraft bool `json:"is_draft,omitempty"`
}

// ExampleSet returns the curated named examples published for SubmitQuestionnaireRequest in the OpenAPI spec
func (SubmitQuestionnaireRequest) ExampleSet() map[string]any {
	return map[string]any{
		"SubmitQuestionnaireRequest": SubmitQuestionnaireRequest{
			Data: map[string]any{
				"q1": "Answer to question 1",
				"q2": "Answer to question 2",
				"q3": map[string]any{
					"nested": "data",
				},
			},
		},
	}
}

// SubmitQuestionnaireResponse is the response after successfully submitting questionnaire data
type SubmitQuestionnaireResponse struct {
	// DocumentDataID is the document_data_id value
	DocumentDataID string `json:"document_data_id"`
	// Status is the status value
	Status string `json:"status"`
	// CompletedAt is the completed_at value
	CompletedAt string `json:"completed_at,omitempty"`
}

// ExampleResponse returns an example SubmitQuestionnaireResponse for OpenAPI documentation
func (r *SubmitQuestionnaireResponse) ExampleResponse() any {
	return SubmitQuestionnaireResponse{
		DocumentDataID: "document_data_id_here",
		Status:         "COMPLETED",
		CompletedAt:    "2024-01-01T00:00:00Z",
	}
}

// ExampleSet returns the curated named examples published for SubmitQuestionnaireResponse in the OpenAPI spec
func (SubmitQuestionnaireResponse) ExampleSet() map[string]any {
	return map[string]any{
		"SubmitQuestionnaireResponse": SubmitQuestionnaireResponse{
			DocumentDataID: "01JCQR8Z9X1A2B3C4D5E6F7G8H",
			Status:         "COMPLETED",
			CompletedAt:    "2024-01-01T12:00:00Z",
		},
	}
}

// ResendQuestionnaireRequest contains fields for requesting a new questionnaire auth email
type ResendQuestionnaireRequest struct {
	// Email is the email address associated with the assessment response
	Email string `json:"email" description:"The email address associated with the assessment response"`
	// AssessmentID is the ID of the assessment
	AssessmentID string `json:"assessment_id" description:"The ID of the assessment"`
}

// Validate ensures the required fields are set on the ResendQuestionnaireRequest
func (r *ResendQuestionnaireRequest) Validate() error {
	if r.Email == "" {
		return rout.NewMissingRequiredFieldError("email")
	}

	if r.AssessmentID == "" {
		return rout.NewMissingRequiredFieldError("assessment_id")
	}

	return nil
}

// ExampleSet returns the curated named examples published for ResendQuestionnaireRequest in the OpenAPI spec
func (ResendQuestionnaireRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ResendQuestionnaireRequest": ResendQuestionnaireRequest{
			Email:        "vendor@example.com",
			AssessmentID: "01JCQR8Z9X1A2B3C4D5E6F7G8H",
		},
	}
}

// =================
// IMPERSONATION
// =================
//

const (
	// MinImpersonationReasonLength is the minimum length for impersonation reason
	MinImpersonationReasonLength = 10
	// MaxImpersonationReasonLength is the maximum length for impersonation reason
	MaxImpersonationReasonLength = 500
)

// StartImpersonationRequest represents a request to start impersonating a user
type StartImpersonationRequest struct {
	// TargetUserID is the target_user_id value
	TargetUserID string `json:"target_user_id" validate:"required" description:"The ID of the user to impersonate"`
	// Type is the type value
	Type string `json:"type" validate:"required,oneof=support job admin" description:"The type of impersonation (support, job, admin)"`
	// Reason is the reason value
	Reason string `json:"reason" validate:"required,min=10,max=500" description:"Reason for the impersonation"`
	// Duration is the duration_hours value
	Duration *int `json:"duration_hours,omitempty" description:"Duration in hours (optional, defaults to 1 hour)"`
	// OrganizationID is the organization_id value
	OrganizationID string `json:"organization_id,omitempty" description:"Organization context for impersonation"`
}

// StartImpersonationResponse represents the response when starting impersonation
type StartImpersonationResponse struct {
	// Reply is the reply value
	rout.Reply
	// Token is the token value
	Token string `json:"token" description:"The impersonation token"`
	// ExpiresAt is the expires_at value
	ExpiresAt time.Time `json:"expires_at" description:"When the impersonation token expires"`
	// SessionID is the session_id value
	SessionID string `json:"session_id" description:"The impersonation session ID"`
	// Message is the message value
	Message string `json:"message" description:"Success message"`
}

// ExampleResponse returns an example StartImpersonationResponse for OpenAPI documentation
func (r *StartImpersonationResponse) ExampleResponse() any {
	return StartImpersonationResponse{
		Success:   true,
		Token:     "impersonation_token_example",
		ExpiresAt: exampleTime(time.Hour),
		SessionID: exampleULID("session"),
		Message:   "Impersonation session started successfully",
	}
}

// EndImpersonationRequest represents a request to end an impersonation session
type EndImpersonationRequest struct {
	// SessionID is the session_id value
	SessionID string `json:"session_id" validate:"required" description:"The session ID to end"`
	// Reason is the reason value
	Reason string `json:"reason,omitempty" description:"Optional reason for ending the session"`
}

// EndImpersonationResponse represents the response when ending impersonation
type EndImpersonationResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message" description:"Success message"`
}

// ExampleResponse returns an example EndImpersonationResponse for OpenAPI documentation
func (r *EndImpersonationResponse) ExampleResponse() any {
	return EndImpersonationResponse{
		Success: true,
		Message: "Impersonation session ended successfully",
	}
}

// Validate ensures the required fields are set on the StartImpersonationRequest
func (r *StartImpersonationRequest) Validate() error {
	r.TargetUserID = strings.TrimSpace(r.TargetUserID)
	r.Type = strings.TrimSpace(r.Type)
	r.Reason = strings.TrimSpace(r.Reason)
	r.OrganizationID = strings.TrimSpace(r.OrganizationID)

	switch {
	case r.TargetUserID == "":
		return rout.NewMissingRequiredFieldError("target_user_id")
	case r.Type == "":
		return rout.NewMissingRequiredFieldError("type")
	case r.Reason == "":
		return rout.NewMissingRequiredFieldError("reason")
	case len(r.Reason) < MinImpersonationReasonLength:
		return rout.InvalidField("reason must be at least 10 characters")
	case len(r.Reason) > MaxImpersonationReasonLength:
		return rout.InvalidField("reason must be less than 500 characters")
	}

	return nil
}

// Validate ensures the required fields are set on the EndImpersonationRequest
func (r *EndImpersonationRequest) Validate() error {
	r.SessionID = strings.TrimSpace(r.SessionID)
	r.Reason = strings.TrimSpace(r.Reason)

	if r.SessionID == "" {
		return rout.NewMissingRequiredFieldError("session_id")
	}

	return nil
}

// SupportCallbackRequest carries the second factor identity provider authorization code and state
type SupportCallbackRequest struct {
	// Code is the authorization code returned by the identity provider
	Code string `json:"code" query:"code" description:"authorization code"`
	// State is the state value returned by the identity provider
	State string `json:"state" query:"state" description:"state value"`
}

// ExampleSupportCallbackRequest is an example request for OpenAPI documentation
var ExampleSupportCallbackRequest = SupportCallbackRequest{
	Code:  "authcode123",
	State: "state123",
}

// SupportAccessResponse represents the support session token returned after the second factor completes
type SupportAccessResponse struct {
	// Reply is the reply value
	rout.Reply
	// AuthData contains the session token required for subsequent authenticated requests
	AuthData
	// Token is the support session token to use as the Impersonation Authorization scheme
	Token string `json:"token" description:"The support access token"`
	// ExpiresAt is when the support token expires
	ExpiresAt time.Time `json:"expires_at" description:"When the support access token expires"`
	// SessionID is the support access session id
	SessionID string `json:"session_id" description:"The support access session ID"`
	// OrganizationID is the organization the support session is scoped to, for the impersonation banner
	OrganizationID string `json:"organization_id" description:"The organization the support session is scoped to"`
	// Impersonator is the individual who completed the second factor, for the impersonation banner and audit
	Impersonator string `json:"impersonator" description:"The individual acting in the support session"`
	// Message is a human readable success message
	Message string `json:"message" description:"Success message"`
}

// ExampleResponse returns an example SupportAccessResponse for OpenAPI documentation
func (r *SupportAccessResponse) ExampleResponse() any {
	return SupportAccessResponse{
		Success:   true,
		Session:   "session",
		Token:     "imp_" + exampleULID("token"),
		ExpiresAt: exampleTime(time.Hour),
		SessionID: exampleULID("session"),
		Message:   "Support access session started successfully",
	}
}

// ExampleSupportAccessResponse is an example response for OpenAPI documentation
var ExampleSupportAccessResponse = SupportAccessResponse{
	Success:   true,
	Session:   "session",
	Token:     "imp_" + exampleULID("token"),
	ExpiresAt: exampleTime(time.Hour),
	SessionID: exampleULID("session"),
	Message:   "Support access session started successfully",
}

// =========
// OAUTH INTEGRATIONS
// =========

// ListIntegrationsResponse is the response for listing integrations
type ListIntegrationsResponse struct {
	// Reply is the reply value
	rout.Reply
	// Integrations is the integrations value
	Integrations any `json:"integrations"` // Will be []*ent.Integration
}

// DeleteIntegrationResponse is the response for deleting an integration
type DeleteIntegrationResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is a user-facing summary of the disconnect action
	Message string `json:"message"`
	// DeletedID is the installation record ID that was removed
	DeletedID string `json:"deletedId,omitempty"`
	// RedirectURL is a provider URL the user should visit to complete external teardown
	RedirectURL string `json:"redirectUrl,omitempty"`
	// Details is an opaque provider-specific payload describing teardown actions taken or required
	Details json.RawMessage `json:"details,omitempty"`
}

// GetIntegrationTokenRequest is the request for getting integration tokens
type GetIntegrationTokenRequest struct {
	// Provider is the provider value
	Provider string `param:"provider" description:"OAuth provider (github, slack, etc.)" example:"github"`
}

// DeleteIntegrationRequest is the request for deleting an integration
type DeleteIntegrationRequest struct {
	// ID is the id value
	ID string `param:"id" description:"Integration ID" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// GetIntegrationStatusRequest is the request for checking integration status
type GetIntegrationStatusRequest struct {
	// Provider is the provider value
	Provider string `param:"provider" description:"OAuth provider (github, slack, etc.)" example:"github"`
}

// Validate validates the GetIntegrationTokenRequest
func (r *GetIntegrationTokenRequest) Validate() error {
	r.Provider = strings.TrimSpace(r.Provider)
	if r.Provider == "" {
		return errProviderRequired
	}

	return nil
}

// Validate validates the DeleteIntegrationRequest
func (r *DeleteIntegrationRequest) Validate() error {
	r.ID = strings.TrimSpace(r.ID)
	if r.ID == "" {
		return errIntegrationIDRequired
	}

	return nil
}

// Validate validates the GetIntegrationStatusRequest
func (r *GetIntegrationStatusRequest) Validate() error {
	r.Provider = strings.TrimSpace(r.Provider)
	if r.Provider == "" {
		return errProviderRequired
	}

	return nil
}

// =========
// OAUTH INTEGRATION REQUESTS/RESPONSES
// =========

// OAuthFlowRequest represents the initial OAuth flow request
type OAuthFlowRequest struct {
	// Provider is the provider value
	Provider string `json:"provider" description:"OAuth provider (github, slack, etc.)" example:"github"`
	// IntegrationID scopes the OAuth callback credential save to a specific integration record.
	IntegrationID string `json:"integrationId,omitempty" description:"Optional integration ID to attach OAuth credentials to" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	// RedirectURI is the redirectUri value
	RedirectURI string `json:"redirectUri,omitempty" description:"Custom redirect URI after OAuth flow" example:"https://app.example.com/integrations"`
	// Scopes is the scopes value
	Scopes []string `json:"scopes,omitempty" description:"Additional OAuth scopes to request"` // example: ["repo", "gist"]
}

// Validate ensures the required fields are set on the OAuthFlowRequest
func (r *OAuthFlowRequest) Validate() error {
	r.Provider = strings.TrimSpace(strings.ToLower(r.Provider))

	if r.Provider == "" {
		return rout.NewMissingRequiredFieldError("provider")
	}

	// Clean up scopes
	cleanScopes := make([]string, 0, len(r.Scopes))
	for _, scope := range r.Scopes {
		if trimmed := strings.TrimSpace(scope); trimmed != "" {
			cleanScopes = append(cleanScopes, trimmed)
		}
	}

	r.Scopes = cleanScopes

	return nil
}

// OAuthFlowResponse contains the OAuth authorization URL
type OAuthFlowResponse struct {
	// Reply is the reply value
	rout.Reply
	// AuthURL is the authUrl value
	AuthURL string `json:"authUrl" description:"URL to redirect user to for OAuth authorization" example:"https://github.com/login/oauth/authorize?client_id=..."`
	// State is the state value
	State string `json:"state,omitempty" description:"OAuth state parameter for security" example:"eyJvcmdJRCI6IjAxSE..."`
	// Message is the message value
	Message string `json:"message,omitempty" description:"Optional message (e.g., for authentication required)" example:"Authentication required. Please login first."`
	// RequiresLogin is the requiresLogin value
	RequiresLogin bool `json:"requiresLogin,omitempty" description:"Whether user needs to login before OAuth flow"`
}

// ExampleResponse returns an example OAuthFlowResponse for OpenAPI documentation
func (r *OAuthFlowResponse) ExampleResponse() any {
	return OAuthFlowResponse{
		Success:       true,
		AuthURL:       "https://github.com/login/oauth/authorize?client_id=example&state=eyJvcmdJRCI6IjAxSE",
		State:         "eyJvcmdJRCI6IjAxSE",
		Message:       "",
		RequiresLogin: false,
	}
}

// ExampleStartImpersonationRequest is an example request for OpenAPI documentation
var ExampleStartImpersonationRequest = StartImpersonationRequest{
	TargetUserID: exampleULID("user_alt"),
	Type:         "support",
	Reason:       "Customer support assistance for account recovery",
	Duration:     nil, // Use default
}

// ExampleStartImpersonationResponse is an example response for OpenAPI documentation
var ExampleStartImpersonationResponse = StartImpersonationResponse{
	Success:   true,
	Token:     "imp_" + exampleULID("token"),
	ExpiresAt: exampleTime(time.Hour),
	SessionID: exampleULID("session"),
	Message:   "Impersonation session started successfully",
}

// ExampleEndImpersonationRequest is an example request for OpenAPI documentation
var ExampleEndImpersonationRequest = EndImpersonationRequest{
	SessionID: exampleULID("session"),
	Reason:    "Support task completed",
}

// ExampleEndImpersonationResponse is an example response for OpenAPI documentation
var ExampleEndImpersonationResponse = EndImpersonationResponse{
	Success: true,
	Message: "Impersonation session ended successfully",
}

// ExampleOAuthFlowResponse is an example OAuth flow response for OpenAPI documentation
var ExampleOAuthFlowResponse = OAuthFlowResponse{
	Success:       true,
	AuthURL:       "https://github.com/login/oauth/authorize?client_id=...&state=eyJvcmdJRCI6IjAxSE...",
	State:         "eyJvcmdJRCI6IjAxSE...",
	Message:       "",
	RequiresLogin: false,
}

// GitHubAppWebhookResponse acknowledges GitHub App webhooks.
type GitHubAppWebhookResponse struct {
	// Reply is the reply value
	rout.Reply
	// Persisted is the persisted value
	Persisted map[string]any `json:"persisted,omitempty" description:"Summary of persisted alerts"`
}

// ExampleResponse returns an example GitHubAppWebhookResponse.
func (r *GitHubAppWebhookResponse) ExampleResponse() any {
	return GitHubAppWebhookResponse{
		Success: true,
		Persisted: map[string]any{
			"created": 1,
			"updated": 0,
			"skipped": 0,
			"total":   1,
		},
	}
}

// =========
// STRIPE WEBHOOK
// =========

// StripeWebhookRequest contains the query parameters for Stripe webhook requests
type StripeWebhookRequest struct {
	// APIVersion is the apiversion value
	APIVersion string `query:"api_version" description:"Stripe API version for this webhook request" example:"2024-11-20.acacia"`
}

// Validate ensures the StripeWebhookRequest is valid
func (r *StripeWebhookRequest) Validate() error {
	// API version is optional, no validation required
	return nil
}

// =========
// PRODUCTS
// =========

// ProductCatalogRequest
type ProductCatalogRequest struct {
	// IncludeBeta is the includebeta value
	IncludeBeta bool `query:"include_beta" description:"Whether to include beta products in the catalog" example:"false"`
	// IncludePrivate is the includeprivate value
	IncludePrivate bool `query:"include_private" description:"Whether to include private products in the catalog" example:"false"`
}

// ProductCatalogResponse holds the fields that are sent on a response to the `/products` endpoint
type ProductCatalogResponse struct {
	// Reply is the reply value
	rout.Reply
	// Catalog is the catalog value
	models.Catalog
}

// OnboardingQuestionsRequest holds the fields accepted by the onboarding questions endpoint
type OnboardingQuestionsRequest struct{}

// Validate ensures the required fields are set on the OnboardingQuestionsRequest
func (r *OnboardingQuestionsRequest) Validate() error {
	// no fields are required
	return nil
}

// OnboardingQuestionsResponse holds the fields sent on a response to the onboarding questions endpoint.
type OnboardingQuestionsResponse struct {
	// Reply is the reply value.
	rout.Reply
	// Version is the onboarding questionnaire version.
	Version string `json:"version"`
	// Steps is the list of onboarding steps and questions.
	Steps []models.Step `json:"steps"`
}

// Validate ensures the required fields are set on the ProductCatalogRequest
func (r *ProductCatalogRequest) Validate() error {
	// all fields are optional, if none are set only public proucts are returned
	return nil
}

// ExampleSet returns the curated named examples published for ProductCatalogRequest in the OpenAPI spec
func (ProductCatalogRequest) ExampleSet() map[string]any {
	return map[string]any{
		"ProductCatalogRequest": ProductCatalogRequest{
			IncludeBeta:    false,
			IncludePrivate: false,
		},
	}
}

// ExampleSet returns the curated named examples published for ProductCatalogResponse in the OpenAPI spec
func (ProductCatalogResponse) ExampleSet() map[string]any {
	return map[string]any{
		"ProductCatalogResponse": ProductCatalogResponse{
			Reply: rout.Reply{Success: true},
			Catalog: models.Catalog{
				Addons:  map[string]models.Feature{},
				Version: "v0.0.1",
				SHA:     "12a4a1212888e9316a16826ba074b37230b4b7ba903cd8d7e627e4a8d03a6211",
				Modules: map[string]models.Feature{
					string(models.CatalogComplianceModule): {
						Audience: "public",
						Billing: models.Billing{Prices: []models.ItemPrice{{
							Interval:   "month",
							LookupKey:  "price_compliance_monthly",
							Nickname:   "price_compliance_monthly",
							PriceID:    "price_1S3qX6JIzM4Pa2ZcRtuinRdG",
							UnitAmount: int64(45000), //nolint:mnd
						}, {
							Interval:   "year",
							LookupKey:  "price_compliance_annually",
							Nickname:   "price_compliance_annually",
							PriceID:    "price_1S3qX7JIzM4Pa2ZchMVxiS1l",
							UnitAmount: int64(500000), //nolint:mnd
						}}},
						Description:          "Core Compliance Automation and Standards Library",
						DisplayName:          "Core Compliance Module",
						IncludeWithTrial:     true,
						LookupKey:            "compliance_module",
						MarketingDescription: "Automate evidence collection and task tracking to simplify SOC 2, ISO 27001, and other certification workflows",
						ProductID:            "prod_SzqDyAvxP2D7fA",
						Usage:                &models.Usage{EvidenceStorageGB: int64(25000)}, //nolint:mnd
					},
				}},
		},
	}
}

// DisconnectIntegrationRequest is the request payload for disconnecting an integration
type DisconnectIntegrationRequest struct {
	// IntegrationID is the integration ID to disconnect
	IntegrationID string `param:"integrationID" description:"Integration ID to disconnect" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

// ExampleSet returns the curated named examples published for DisconnectIntegrationRequest in the OpenAPI spec
func (DisconnectIntegrationRequest) ExampleSet() map[string]any {
	return map[string]any{
		"DisconnectIntegrationRequest": DisconnectIntegrationRequest{
			IntegrationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// =========
// SNAPSHOT
// =========

// SnapshotRequest contains fields for a snapshot request to the `/snapshot` endpoint
type SnapshotRequest struct {
	// URL is the url value
	URL string `json:"url" description:"The URL of the domain to take a snapshot of" example:"https://www.example.com"`
	// WaitForSelector is the waitForSelector value
	WaitForSelector string `json:"waitForSelector,omitempty" description:"optional CSS selector to wait for before taking the snapshot" example:"img#main-image"`
}

// SnapshotResponse holds the fields that are sent on a response to the `/snapshot` endpoint
type SnapshotResponse struct {
	// Reply is the reply value
	rout.Reply
	// Message is the message value
	Message string `json:"message"`
	// Image is the image value
	Image string `json:"image" description:"Base64-encoded image data of the snapshot"`
	// MIMEType is the mimeType value
	MIMEType string `json:"mimeType" description:"MIME type of the snapshot image" example:"image/png"`
}

// ExampleResponse returns an example SnapshotResponse for OpenAPI documentation
func (r *SnapshotResponse) ExampleResponse() any {
	return ExampleSnapshotSuccessResponse
}

// Validate ensures the required fields are set on the SnapshotRequest request
func (r *SnapshotRequest) Validate() error {
	if r.URL == "" {
		return rout.NewMissingRequiredFieldError("url")
	}

	u, err := url.Parse(r.URL)
	if err != nil {
		return rout.InvalidField("url must be a valid URL")
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		// set to https by default
		u.Scheme = "https"
		r.URL = u.String()
	}

	return nil
}

// ExampleSnapshotSuccessRequest is an example of a successful snapshot request for OpenAPI documentation
var ExampleSnapshotSuccessRequest = SnapshotRequest{
	URL:             "https://www.example.com",
	WaitForSelector: "img#main-image",
}

// ExampleSnapshotSuccessResponse is an example of a successful snapshot response for OpenAPI documentation
var ExampleSnapshotSuccessResponse = SnapshotResponse{
	Success:  true,
	Message:  "Snapshot taken successfully",
	Image:    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO3Zf6kAAAAASUVORK5CYII=",
	MIMEType: "image/png",
}

// =========
// SCOPES
// =========

// ScopesRequest contains scopes that can be used for an API token
type ScopesRequest struct{}

// ScopesResponse holds the fields that are sent on a response to the `/scopes` endpoint
type ScopesResponse struct {
	// Reply is the reply value
	rout.Reply
	// Scopes is a map of object types to the scopes
	Scopes map[string][]string `json:"scopes,omitempty" description:"A map of object types to operations that can be set for an API Token"`
}

// ExampleResponse returns an example ScopesResponse for OpenAPI documentation
func (r *ScopesResponse) ExampleResponse() any {
	return ExampleScopesResponse
}

// Validate ensures the required fields are set on the ScopesRequest
func (r *ScopesRequest) Validate() error {
	return nil
}

// ExampleSet returns the curated named examples published for ScopesRequest in the OpenAPI spec
func (ScopesRequest) ExampleSet() map[string]any {
	return map[string]any{"ScopesRequest": ScopesRequest{}}
}

// ExampleScopesResponse is an example of a successful `/scopes` response for OpenAPI documentation
var ExampleScopesResponse = ScopesResponse{
	Success: true,
	Scopes: map[string][]string{
		"internal_policy": {"read", "write", "delete"},
		"procedure":       {"read", "write", "delete"},
		"control":         {"read", "write", "delete"},
	},
}

// =========
// Roles
// =========

// RolesRequest contains roles that can be assigned to users on top of org roles
type RolesRequest struct{}

// RolesResponse holds the fields that are sent on a response to the `/roles` endpoint
type RolesResponse struct {
	// Reply is the reply value
	rout.Reply
	// Roles is a list of organization responsibility roles that can be assigned.
	Roles []fgascopes.OrganizationRole `json:"roles,omitempty" description:"Organization roles and responsibilities that can be assigned"`
}

// ExampleResponse returns an example RolesResponse for OpenAPI documentation
func (r *RolesResponse) ExampleResponse() any {
	return ExampleRolesResponse
}

// Validate ensures the required fields are set on the RolesRequest
func (r *RolesRequest) Validate() error {
	return nil
}

// ExampleSet returns the curated named examples published for RolesRequest in the OpenAPI spec
func (RolesRequest) ExampleSet() map[string]any {
	return map[string]any{"RolesRequest": RolesRequest{}}
}

// ExampleRolesResponse is an example of a successful `/roles` response for OpenAPI documentation
var ExampleRolesResponse = RolesResponse{
	Success: true,
	Roles: []fgascopes.OrganizationRole{
		{
			ID:          "policy_manager",
			Name:        "Policy Manager",
			Description: "Can manage all policies and procedures",
		},
		{
			ID:          "risk_manager",
			Name:        "Risk Manager",
			Description: "Can manage risks, vulnerabilities, and findings",
		},
	},
}

// OrganizationRolesRequest contains functional roles that can be assigned to users or groups in addition to their base level org role such as member, admin, etc.
type OrganizationRolesRequest struct {
	OrganizationID string   `json:"organization_id,omitempty" description:"The ID of the organization to assign roles in. Defaults to the authenticated organization." example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	Role           string   `json:"role" description:"The organization responsibility role to assign" example:"policy_manager"`
	UserIDs        []string `json:"user_ids,omitempty" description:"User IDs to assign the role to"`
	GroupIDs       []string `json:"group_ids,omitempty" description:"Group IDs to assign the role to"`
}

// OrganizationRolesResponse contains the newly assigned/removed role.
type OrganizationRolesResponse struct {
	rout.Reply
	OrganizationID string `json:"organization_id" description:"The ID of the organization the role was applied to" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
	Role           string `json:"role" description:"The organization responsibility role" example:"policy_manager"`
}

// AccountRolesMeRequest contains no input; it uses the authenticated caller.
type AccountRolesMeRequest struct{}

// AccountRolesMeResponse holds the organization responsibility roles assigned to the authenticated caller.
type AccountRolesMeResponse struct {
	rout.Reply
	Roles          []fgascopes.OrganizationRole `json:"roles" description:"Organization responsibility roles assigned to the authenticated caller"`
	OrganizationID string                       `json:"organization_id" description:"The ID of the organization the roles apply to" example:"01J4HMNDSZCCQBTY93BF9CBF5D"`
}

func (r *OrganizationRolesRequest) Validate() error {
	if r.Role == "" {
		return rout.NewMissingRequiredFieldError("role")
	}

	if !fgascopes.IsOrganizationRole(r.Role) {
		return rout.InvalidField("role")
	}

	if len(r.UserIDs) == 0 && len(r.GroupIDs) == 0 {
		return rout.NewMissingRequiredFieldError("user_ids or group_ids")
	}

	return nil
}

func (r *AccountRolesMeRequest) Validate() error {
	return nil
}

// ExampleSet returns the curated named examples published for OrganizationRolesRequest in the OpenAPI spec
func (OrganizationRolesRequest) ExampleSet() map[string]any {
	return map[string]any{
		"OrganizationRolesRequest": OrganizationRolesRequest{
			OrganizationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
			Role:           "policy_manager",
			UserIDs:        []string{"01J4EXD5MM60CX4YNYN0DEE3Y1"},
			GroupIDs:       []string{"01J4EXD5MM60CX4YNYN0DEE3Y2"},
		},
	}
}

// ExampleSet returns the curated named examples published for OrganizationRolesResponse in the OpenAPI spec
func (OrganizationRolesResponse) ExampleSet() map[string]any {
	return map[string]any{
		"OrganizationRolesResponse": OrganizationRolesResponse{
			Reply:          rout.Reply{Success: true},
			OrganizationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
			Role:           "policy_manager",
		},
	}
}

// ExampleSet returns the curated named examples published for AccountRolesMeRequest in the OpenAPI spec
func (AccountRolesMeRequest) ExampleSet() map[string]any {
	return map[string]any{"AccountRolesMeRequest": AccountRolesMeRequest{}}
}

// ExampleSet returns the curated named examples published for AccountRolesMeResponse in the OpenAPI spec
func (AccountRolesMeResponse) ExampleSet() map[string]any {
	return map[string]any{
		"AccountRolesMeResponse": AccountRolesMeResponse{
			Reply: rout.Reply{Success: true},
			Roles: []fgascopes.OrganizationRole{
				{
					ID:          "policy_manager",
					Name:        "Policy Manager",
					Description: "Can manage all policies and procedures",
				},
			},
			OrganizationID: "01J4HMNDSZCCQBTY93BF9CBF5D",
		},
	}
}

// =========
// CLI LOGIN
// =========

const (
	// CodeChallengeMethodS256 is the only PKCE code challenge method accepted for CLI login
	CodeChallengeMethodS256 = "S256"
	// CLIAuthorizeDenied is the error value sent to the loopback redirect when the user denies the request
	CLIAuthorizeDenied = "access_denied"
	// s256ChallengeLength is the length of an unpadded base64url encoded SHA-256 digest
	s256ChallengeLength = 43
	// loopbackScheme is the only scheme accepted for a CLI loopback redirect
	loopbackScheme = "http"
)

// loopbackHosts are the only hosts accepted for a CLI loopback redirect, on any port
var loopbackHosts = []string{"127.0.0.1", "localhost"}

// IsLoopbackRedirectURI reports whether the URI is a plain http URL on the loopback interface
func IsLoopbackRedirectURI(redirectURI string) bool {
	parsed, err := url.Parse(strings.TrimSpace(redirectURI))
	if err != nil {
		return false
	}

	return parsed.Scheme == loopbackScheme && parsed.User == nil && slices.Contains(loopbackHosts, parsed.Hostname())
}

// CLIAuthorizeRequest registers a pending CLI login that a signed in user approves in the browser
type CLIAuthorizeRequest struct {
	// CodeChallenge is the PKCE challenge derived from the verifier the CLI keeps
	CodeChallenge string `json:"code_challenge" description:"The base64url encoded SHA-256 digest of the code verifier" example:"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"`
	// CodeChallengeMethod is the PKCE challenge method, only S256 is accepted
	CodeChallengeMethod string `json:"code_challenge_method" description:"The code challenge method, must be S256" example:"S256"`
	// RedirectURI is the loopback address the CLI listens on for the result
	RedirectURI string `json:"redirect_uri" description:"The http loopback address the CLI is listening on" example:"http://127.0.0.1:53124"`
	// State is the opaque value echoed back on the loopback redirect
	State string `json:"state" description:"An opaque value returned to the CLI on the loopback redirect" example:"Zx3kq0pJ9u1c"`
	// OrganizationID is the organization the CLI session must be issued for, when set only a user signed in to that organization can approve
	OrganizationID string `json:"organization_id,omitempty" description:"The organization the CLI session must be issued for" example:"01J4EXD5MM60CX4YNYN0DEE3Y1"`
}

// Validate ensures the required fields are set on the CLIAuthorizeRequest and that only an S256 challenge and a loopback redirect are accepted
func (r *CLIAuthorizeRequest) Validate() error {
	r.CodeChallenge = strings.TrimSpace(r.CodeChallenge)
	r.CodeChallengeMethod = strings.TrimSpace(r.CodeChallengeMethod)
	r.RedirectURI = strings.TrimSpace(r.RedirectURI)
	r.State = strings.TrimSpace(r.State)
	r.OrganizationID = strings.TrimSpace(r.OrganizationID)

	switch {
	case r.CodeChallenge == "":
		return rout.NewMissingRequiredFieldError("code_challenge")
	case r.CodeChallengeMethod == "":
		return rout.NewMissingRequiredFieldError("code_challenge_method")
	case r.RedirectURI == "":
		return rout.NewMissingRequiredFieldError("redirect_uri")
	case r.State == "":
		return rout.NewMissingRequiredFieldError("state")
	case r.CodeChallengeMethod != CodeChallengeMethodS256:
		return rout.InvalidField("code_challenge_method")
	case len(r.CodeChallenge) != s256ChallengeLength:
		return rout.InvalidField("code_challenge")
	case !IsLoopbackRedirectURI(r.RedirectURI):
		return rout.InvalidField("redirect_uri")
	}

	if _, err := base64.RawURLEncoding.DecodeString(r.CodeChallenge); err != nil {
		return rout.InvalidField("code_challenge")
	}

	return nil
}

// ExampleSet returns the curated named examples published for CLIAuthorizeRequest in the OpenAPI spec
func (CLIAuthorizeRequest) ExampleSet() map[string]any {
	return map[string]any{
		"CLIAuthorizeRequest": CLIAuthorizeRequest{
			CodeChallenge:       "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
			CodeChallengeMethod: CodeChallengeMethodS256,
			RedirectURI:         "http://127.0.0.1:53124",
			State:               "Zx3kq0pJ9u1c",
		},
	}
}

// CLIAuthorizeResponse is the response for a registered CLI login
type CLIAuthorizeResponse struct {
	// Reply is the reply value
	rout.Reply
	// RequestID identifies the pending CLI login
	RequestID string `json:"request_id" description:"The identifier of the pending CLI login"`
	// AuthorizeURL is the console page the user opens to approve the CLI login
	AuthorizeURL string `json:"authorize_url" description:"The console URL to open in the browser to approve the CLI login"`
}

// ExampleSet returns the curated named examples published for CLIAuthorizeResponse in the OpenAPI spec
func (CLIAuthorizeResponse) ExampleSet() map[string]any {
	return map[string]any{
		"CLIAuthorizeResponse": CLIAuthorizeResponse{
			Reply:        rout.Reply{Success: true},
			RequestID:    "pZ0mW3o0b8e1rT5yUq2LxA",
			AuthorizeURL: "https://console.theopenlane.io/cli/authorize?request=pZ0mW3o0b8e1rT5yUq2LxA",
		},
	}
}

// CLIAuthorizeDecisionRequest approves or denies a pending CLI login
type CLIAuthorizeDecisionRequest struct {
	// RequestID identifies the pending CLI login
	RequestID string `json:"request_id" description:"The identifier of the pending CLI login"`
	// Approved is true when the user approves the CLI login, otherwise the request is denied
	Approved bool `json:"approved" description:"Whether the user approved the CLI login"`
}

// Validate ensures the required fields are set on the CLIAuthorizeDecisionRequest
func (r *CLIAuthorizeDecisionRequest) Validate() error {
	r.RequestID = strings.TrimSpace(r.RequestID)

	if r.RequestID == "" {
		return rout.NewMissingRequiredFieldError("request_id")
	}

	return nil
}

// CLIAuthorizeDecisionResponse is the response for a decided CLI login
type CLIAuthorizeDecisionResponse struct {
	// Reply is the reply value
	rout.Reply
	// RedirectURI is the loopback address to send the browser to, carrying the code or the error
	RedirectURI string `json:"redirect_uri"`
}

// CLITokenRequest exchanges the single use code from an approved CLI login for a session
type CLITokenRequest struct {
	// Code is the single use code delivered to the loopback redirect
	Code string `json:"code" description:"The single use code delivered to the loopback redirect"`
	// CodeVerifier is the PKCE verifier matching the challenge the CLI login was registered with
	CodeVerifier string `json:"code_verifier" description:"The code verifier matching the registered code challenge"`
}

// Validate ensures the required fields are set on the CLITokenRequest
func (r *CLITokenRequest) Validate() error {
	r.Code = strings.TrimSpace(r.Code)
	r.CodeVerifier = strings.TrimSpace(r.CodeVerifier)

	switch {
	case r.Code == "":
		return rout.NewMissingRequiredFieldError("code")
	case r.CodeVerifier == "":
		return rout.NewMissingRequiredFieldError("code_verifier")
	}

	return nil
}

// ExampleSet returns the curated named examples published for CLITokenRequest in the OpenAPI spec
func (CLITokenRequest) ExampleSet() map[string]any {
	return map[string]any{
		"CLITokenRequest": CLITokenRequest{
			Code:         "b0Jr1m2c3d4e5f6g7h8i9j",
			CodeVerifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk",
		},
	}
}

// =========
// OAuth Authorization Server
// =========

// OAuthAuthorizationRequestRequest loads a pending OAuth authorization request for the consent screen
type OAuthAuthorizationRequestRequest struct {
	// RequestID is the pending authorization request from the authorize redirect
	RequestID string `param:"requestID" description:"The pending authorization request ID" example:"tolq_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0"`
}

// Validate ensures the required fields are set on the OAuthAuthorizationRequestRequest
func (r *OAuthAuthorizationRequestRequest) Validate() error {
	if r.RequestID == "" {
		return rout.NewMissingRequiredFieldError("requestID")
	}

	return nil
}

// ExampleSet returns the curated named examples published for OAuthAuthorizationRequestRequest in the OpenAPI spec
func (OAuthAuthorizationRequestRequest) ExampleSet() map[string]any {
	return map[string]any{"OAuthAuthorizationRequestRequest": ExampleOAuthAuthorizationRequestRequest}
}

// ExampleOAuthAuthorizationRequestRequest is an example authorization request lookup for OpenAPI documentation
var ExampleOAuthAuthorizationRequestRequest = OAuthAuthorizationRequestRequest{
	RequestID: "tolq_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0",
}

// OAuthAuthorizationRequestReply is a pending OAuth authorization request shown on the consent screen
type OAuthAuthorizationRequestReply struct {
	// Reply is the reply value
	rout.Reply
	// RequestID is the pending authorization request
	RequestID string `json:"requestID"`
	// ClientID is the application's client_id
	ClientID string `json:"clientID"`
	// ClientName is the application's display name
	ClientName string `json:"clientName"`
	// ClientURI is the application's home page
	ClientURI string `json:"clientURI,omitempty"`
	// LogoURI is the application's logo
	LogoURI string `json:"logoURI,omitempty"`
	// Scopes are the scopes the application requested
	Scopes []string `json:"scopes"`
	// Resource is the resource the tokens will be issued for
	Resource string `json:"resource,omitempty"`
	// ExpiresAt is when the request expires
	ExpiresAt time.Time `json:"expiresAt"`
	// Kind is USER or ORGANIZATION when the requested scopes decide it, empty when the user may choose
	Kind enums.OAuthGrantKind `json:"kind,omitempty"`
	// MaxAccessLevel is the highest access level a personal connection may be granted
	MaxAccessLevel enums.OAuthAccessLevel `json:"maxAccessLevel,omitempty"`
	// DefaultScopes are pre-selected on the consent screen for a personal connection
	DefaultScopes []string `json:"defaultScopes,omitempty"`
}

// ExampleResponse returns an example OAuthAuthorizationRequestReply for OpenAPI documentation
func (r *OAuthAuthorizationRequestReply) ExampleResponse() any {
	return ExampleOAuthAuthorizationRequestReply
}

// ExampleOAuthAuthorizationRequestReply is an example pending authorization request for OpenAPI documentation
var ExampleOAuthAuthorizationRequestReply = OAuthAuthorizationRequestReply{
	Reply:          rout.Reply{Success: true},
	RequestID:      "tolq_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0",
	ClientID:       "https://app.example.com/oauth/client.json",
	ClientName:     "Example App",
	Scopes:         []string{"openlane:user", "control:read"},
	Resource:       "https://mcp.theopenlane.io/mcp",
	Kind:           enums.OAuthGrantKindUser,
	MaxAccessLevel: enums.OAuthAccessLevelRead,
	DefaultScopes:  []string{"control:read"},
}

// OAuthRegisteredClient is a known application that can connect to Openlane through OAuth
type OAuthRegisteredClient struct {
	// Name is the registry key of the application
	Name string `json:"name"`
	// ClientID is the application's client_id
	ClientID string `json:"clientID"`
	// DisplayName is the application's display name
	DisplayName string `json:"displayName"`
	// Description summarizes what the application does
	Description string `json:"description,omitempty"`
	// IconURL is the application's logo
	IconURL string `json:"iconURL,omitempty"`
	// Available is whether the organization's plan allows connecting the application
	Available bool `json:"available"`
	// Connected is whether the organization has an active grant for the application
	Connected bool `json:"connected"`
}

// OAuthListedApp is an Openlane app, such as the MCP server, that users connect their own tools to
type OAuthListedApp struct {
	// Name is the config key of the app
	Name string `json:"name"`
	// DisplayName is the app's display name
	DisplayName string `json:"displayName"`
	// Description summarizes what the app does
	Description string `json:"description,omitempty"`
	// IconURL is the app's logo
	IconURL string `json:"iconURL,omitempty"`
	// Resource is the app's URL, the one users give their tool to connect
	Resource string `json:"resource"`
	// Available is whether the organization's plan includes the app
	Available bool `json:"available"`
}

// OAuthClientsReply lists the registered OAuth applications for the caller's organization
type OAuthClientsReply struct {
	// Reply is the reply value
	rout.Reply
	// Clients are the registered applications, sorted by name
	Clients []OAuthRegisteredClient `json:"clients"`
	// Apps are the Openlane apps users can connect tools to, sorted by name
	Apps []OAuthListedApp `json:"apps"`
}

// ExampleResponse returns an example OAuthClientsReply for OpenAPI documentation
func (r *OAuthClientsReply) ExampleResponse() any {
	return ExampleOAuthClientsReply
}

// ExampleOAuthClientsReply is an example list of registered OAuth applications for OpenAPI documentation
var ExampleOAuthClientsReply = OAuthClientsReply{
	Reply: rout.Reply{Success: true},
	Clients: []OAuthRegisteredClient{
		{
			Name:        "example",
			ClientID:    "https://app.example.com/oauth/client.json",
			DisplayName: "Example App",
			Description: "Sync controls from Example App",
			Available:   true,
			Connected:   false,
		},
	},
	Apps: []OAuthListedApp{
		{
			Name:        "mcp",
			DisplayName: "Openlane MCP",
			Description: "Use Openlane from Claude and other MCP clients",
			Resource:    "https://mcp.theopenlane.io/mcp",
			Available:   true,
		},
	},
}

// OAuthConsentRequest is the console's answer to the consent screen, installing into the session's organization
type OAuthConsentRequest struct {
	// RequestID is the pending authorization request
	RequestID string `json:"requestID" description:"The pending authorization request ID" example:"tolq_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0"`
	// Approve is whether the user approved the application
	Approve bool `json:"approve" description:"Whether the user approved the application" example:"true"`
	// Kind is USER to connect for yourself or ORGANIZATION to install for the organization
	Kind enums.OAuthGrantKind `json:"kind" description:"USER or ORGANIZATION, must match the kind the application requested" example:"USER"`
	// AccessLevel is a shorthand for USER installs that send no scopes
	AccessLevel enums.OAuthAccessLevel `json:"accessLevel,omitempty" description:"READ or WRITE, for USER installs that send no scopes" example:"READ"`
	// Scopes are what the user granted, which may be less than the application requested
	Scopes []string `json:"scopes,omitempty" description:"The scopes the user granted" example:"control:read"`
}

// Validate ensures the required fields are set on the OAuthConsentRequest
func (r *OAuthConsentRequest) Validate() error {
	if r.RequestID == "" {
		return rout.NewMissingRequiredFieldError("requestID")
	}

	return nil
}

// ExampleSet returns the curated named examples published for OAuthConsentRequest in the OpenAPI spec
func (OAuthConsentRequest) ExampleSet() map[string]any {
	return map[string]any{"OAuthConsentRequest": ExampleOAuthConsentRequest}
}

// ExampleOAuthConsentRequest is an example consent decision for OpenAPI documentation
var ExampleOAuthConsentRequest = OAuthConsentRequest{
	RequestID: "tolq_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0",
	Approve:   true,
	Kind:      enums.OAuthGrantKindUser,
	Scopes:    []string{"openlane:user", "control:read"},
}

// OAuthConsentReply tells the console where to send the browser after the consent decision
type OAuthConsentReply struct {
	// Reply is the reply value
	rout.Reply
	// RedirectURL is the client redirect carrying the code or error
	RedirectURL string `json:"redirectURL"`
}

// ExampleResponse returns an example OAuthConsentReply for OpenAPI documentation
func (r *OAuthConsentReply) ExampleResponse() any {
	return ExampleOAuthConsentReply
}

// ExampleOAuthConsentReply is an example consent response for OpenAPI documentation
var ExampleOAuthConsentReply = OAuthConsentReply{
	Reply:       rout.Reply{Success: true},
	RedirectURL: "https://client.example/callback?code=tolc_01J4HMNDSZCCQBTY93BF9CBF5D.c2VjcmV0&iss=https%3A%2F%2Fapi.theopenlane.io&state=xyz",
}
