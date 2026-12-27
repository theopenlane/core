package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/logx"
)

var (
	// ErrOAuthRequestNotFound is returned when an OAuth authorization request is unknown, used, or expired
	ErrOAuthRequestNotFound = errors.New("authorization request not found or expired")
	// ErrOAuthUserRequired is returned when an OAuth application is approved by anything but a console session
	ErrOAuthUserRequired = errors.New("an interactive user session is required to approve applications")
	// ErrOAuthNoPermission is returned when the user may not install the application in the organization
	ErrOAuthNoPermission = errors.New("you don't have permission to install applications for this organization")
	// ErrOAuthNoOrganization is returned when an OAuth application is approved without an organization in the session
	ErrOAuthNoOrganization = errors.New("select an organization before approving an application")
	// ErrOAuthImpersonation is returned when an OAuth application is approved while impersonating a user
	ErrOAuthImpersonation = errors.New("applications can't be approved while impersonating a user")
	// ErrOAuthKindMismatch is returned when the user picks a different install kind than the application requested
	ErrOAuthKindMismatch = errors.New("the application requested a different kind of install")
	// ErrOAuthInvalidKind is returned when the consent kind is not USER or ORGANIZATION
	ErrOAuthInvalidKind = errors.New("kind must be USER or ORGANIZATION")
	// ErrOAuthInvalidAccess is returned when the consent access level is not READ or WRITE
	ErrOAuthInvalidAccess = errors.New("accessLevel must be READ or WRITE")
	// ErrOAuthBadRedirect is returned when an application's redirect URI is not safe to send the browser to
	ErrOAuthBadRedirect = errors.New("the application's redirect URI is not allowed")
	// ErrOAuthAppNotEnabled is returned when the organization doesn't have the module the application requires
	ErrOAuthAppNotEnabled = errors.New("your organization's plan doesn't include this application")
	// ErrOAuthUnknownResource is returned when a token's resource is no longer a configured application
	ErrOAuthUnknownResource = errors.New("the application this access was granted for is no longer available, reconnect it")
	// ErrOAuthClientNotRegistered is returned when only registered clients are allowed and the client_id isn't one
	ErrOAuthClientNotRegistered = errors.New("this application is not registered with Openlane")
	// ErrOAuthClientNotAllowed is returned when a registered client requests a resource it isn't registered for
	ErrOAuthClientNotAllowed = errors.New("this application isn't allowed to access the requested resource")
	// ErrIntegrationsNotEnabled is returned when the integrations runtime is not configured on this server
	ErrIntegrationsNotEnabled = errors.New("integrations are not enabled")
	// ErrCredentialRequiresAuthFlow is returned when credentials are posted for a connection that is configured through its auth flow
	ErrCredentialRequiresAuthFlow = errors.New("this connection must be configured through its authorization flow")
	// ErrHandlerSourceUnavailable is returned when the handlers package source cannot be loaded for response analysis
	ErrHandlerSourceUnavailable = errors.New("handlers package source unavailable for response analysis")
	// ErrHandlerDeclarationNotFound is returned when a route handler cannot be resolved to a declaration in the handlers package source
	ErrHandlerDeclarationNotFound = errors.New("handler declaration not found for response analysis")
	// ErrBadRequest is returned when the request cannot be processed
	ErrBadRequest = errors.New("invalid request")
	// ErrProcessingRequest is returned when the request cannot be processed
	ErrProcessingRequest = errors.New("error processing request, please try again")
	// ErrMissingRequiredFields is returned when the login request has an empty username or password
	ErrMissingRequiredFields = errors.New("invalid request, missing username and/or password")
	// ErrInvalidInput is returned when the input is invalid
	ErrInvalidInput = errors.New("invalid input")
	// ErrNotFound is returned when the requested object is not found
	ErrNotFound = errors.New("object not found in the database")
	// ErrMissingField is returned when a field is missing duh
	ErrMissingField = errors.New("missing required field")
	// ErrInvalidCredentials is returned when the password is invalid or missing
	ErrInvalidCredentials = errors.New("credentials are missing or invalid")
	// ErrUnverifiedUser is returned when email_verified on the user is false
	ErrUnverifiedUser = errors.New("user is not verified")
	// ErrUnableToVerifyEmail is returned when user's email is not able to be verified
	ErrUnableToVerifyEmail = errors.New("could not verify email")
	// ErrUnableToUnsubscribe is returned when a subscriber cannot be unsubscribed
	ErrUnableToUnsubscribe = errors.New("could not unsubscribe")
	// ErrMaxAttempts is returned when user has requested the max retry attempts to verify their email
	ErrMaxAttempts = errors.New("max attempts verifying email address")
	// ErrOauthAccountMismatch is returned when the email belongs to a user linked to a different account at the oauth provider
	ErrOauthAccountMismatch = errors.New("email is linked to a different account at the oauth provider")
	// ErrNoEmailFound is returned when using an oauth provider and the email address cannot be determined
	ErrNoEmailFound = errors.New("no email found from oauth provider")
	// ErrInvalidProvider is returned when registering a user with an unsupported oauth provider
	ErrInvalidProvider = errors.New("oauth2 provider not supported")
	// ErrProviderDisabled is returned when the provider is configured but inactive
	ErrProviderDisabled = errors.New("provider is currently disabled")
	// ErrMissingOrganizationContext is returned when organization context is missing during OAuth flow
	ErrMissingOrganizationContext = errors.New("missing organization context")
	// ErrInvalidOrganizationContext is returned when organization context does not match authenticated user
	ErrInvalidOrganizationContext = errors.New("invalid organization context")
	// ErrMissingUserContext is returned when user context is missing during OAuth flow
	ErrMissingUserContext = errors.New("missing user context")
	// ErrInvalidUserContext is returned when user context does not match authenticated user
	ErrInvalidUserContext = errors.New("invalid user context")
	// ErrNoAuthUser is returned when the user couldn't be identified by the request
	ErrNoAuthUser = errors.New("could not identify authenticated user in request internal")
	// ErrPassWordResetTokenInvalid is returned when the provided token and secret do not match the stored
	ErrPassWordResetTokenInvalid = errors.New("password reset token invalid")
	// ErrNonUniquePassword is returned when the password was already used
	ErrNonUniquePassword = errors.New("password was already used, please try again")
	// ErrPasswordTooWeak is returned when the password is too weak
	ErrPasswordTooWeak = errors.New("password is too weak: use a combination of upper and lower case letters, numbers, and special characters")
	// ErrMaxDeviceLimit is returned when the user has reached the max device limit
	ErrMaxDeviceLimit = errors.New("max device limit reached")
	// ErrDeviceAlreadyRegistered is returned when the device is already registered
	ErrDeviceAlreadyRegistered = errors.New("device already registered")
	// ErrSubscriberNotFound is returned when the subscriber is not found
	ErrSubscriberNotFound = errors.New("subscriber not found")
	// ErrSubscriptionTokenAlreadyUsed is returned when a single-use subscription verify token is replayed
	ErrSubscriptionTokenAlreadyUsed = errors.New("subscription verification token has already been used")
	// ErrSubscriberUnsubscribed is returned when a verify link is replayed for a contact who unsubscribed
	ErrSubscriberUnsubscribed = errors.New("this subscription has been cancelled, please re-subscribe to receive updates")
	// ErrEmailAlreadyConfirmed is returned when a single-use email verify token is replayed
	ErrEmailAlreadyConfirmed = errors.New("email address has already been verified")
	// ErrExpiredToken is returned when the token has expired
	ErrExpiredToken = errors.New("token has expired")
	// ErrUnauthorized is returned when the user is not authorized to make the request
	ErrUnauthorized = errors.New("not authorized")
	// ErrConflict is returned when the request cannot be processed due to a conflict
	ErrConflict = errors.New("conflict")
	// ErrAlreadySwitchedIntoOrg is returned when a user attempts to switch into an org they are currently authenticated in
	ErrAlreadySwitchedIntoOrg = errors.New("user already switched into organization")
	// ErrNoBillingEmail is returned when the user has no billing email
	ErrNoBillingEmail = errors.New("no billing email found")
	// ErrPersonalOrgsNoBilling is returned when the org ID looked up is a personal org
	ErrPersonalOrgsNoBilling = errors.New("personal orgs do not have billing")
	// ErrInvalidRecoveryCode is returned when the recovery code is invalid
	ErrInvalidRecoveryCode = errors.New("invalid code provided")
	// ErrUnsupportedEventType is returned when the event type is not supported
	ErrUnsupportedEventType = errors.New("unsupported event type")
	// ErrUnableToRegisterJobRunner is returned when the job runner node cannot be registered
	ErrUnableToRegisterJobRunner = errors.New("could not register your job runner at this time")
	// ErrJobRunnerRegistrationTokenExpired is returned when a token has expired
	ErrJobRunnerRegistrationTokenExpired = errors.New("job runner registration token expired")
	// ErrJobRunnerAlreadyRegistered is returned when we hit the ip address unique constraint
	ErrJobRunnerAlreadyRegistered = errors.New("this job runner node exists and cannot be registered twice")
	// ErrMissingOIDCConfig is returned when the OIDC configuration is missing
	ErrMissingOIDCConfig = errors.New("missing OIDC configuration, please contact support")
	// ErrStateMismatch is returned when the state parameter does not match the expected value
	ErrStateMismatch = errors.New("state parameter does not match, possible CSRF attack or session expired")
	// ErrSSOOrganizationMismatch is returned when the SSO callback organization does not match the one the login started with
	ErrSSOOrganizationMismatch = errors.New("organization does not match the sso login request")
	// ErrSSOEmailNotVerified is returned when the identity provider reports the user's email as unverified
	ErrSSOEmailNotVerified = errors.New("identity provider reports the email address as unverified")
	// ErrMissingSSOConfig is returned when the SSO configuration is missing
	ErrNonceMissing = errors.New("missing nonce cookie, possible CSRF attack or session expired")
	// ErrMissingReferer is returned when the referer is missing from the request
	ErrMissingReferer = errors.New("referer is required")
	// ErrInvalidRefererURL is returned when the referer URL is invalid
	ErrInvalidRefererURL = errors.New("invalid referer URL")
	// ErrMissingSlugInPath is returned when the slug is missing from the path
	ErrMissingSlugInPath = errors.New("slug is required in the path for default trust center domain")
	// ErrAccessGrantTokensNotEnabled is returned when a token is requested for an access grant while the oauth server that issues them or the api access of the trust center is not enabled
	ErrAccessGrantTokensNotEnabled = errors.New("api tokens are not enabled")
	// ErrAccessGrantLinkRequired is returned when a token is requested for an access grant with anything other than a link sent for an active grant
	ErrAccessGrantLinkRequired = errors.New("an api token can only be created from the access link the trust center emailed you")
	// ErrTrustCenterCredentialRequired is returned when the record of a person's access is requested without a credential of a trust center
	ErrTrustCenterCredentialRequired = errors.New("a trust center credential is required")
	// ErrAccessRecordCredentialRequired is returned when the record of a person's access is read without the link sent for it or an access credential of a federal agency address
	ErrAccessRecordCredentialRequired = errors.New("the record of your access is available from the link the trust center emailed you or with an API token held by a federal agency address")
	// ErrTrustCenterURLNotResolved is returned when no public URL can be built for a trust center
	ErrTrustCenterURLNotResolved = errors.New("trust center url could not be resolved")
	// ErrTrustCenterNotFound is returned when the trust center is not found
	ErrTrustCenterNotFound = errors.New("trust center not found")
	// ErrAssessmentNotFound is returned when the assessment is not found
	ErrAssessmentNotFound = errors.New("assessment not found")
	// ErrTemplateNotFound is returned when the template is not found
	ErrTemplateNotFound = errors.New("template not found")
	// ErrMissingQuestionnaireContext is returned when the questionnaire context is missing
	ErrMissingQuestionnaireContext = errors.New("missing questionnaire context")
	// ErrMissingAssessmentID is returned when the assessment ID is missing from the context
	ErrMissingAssessmentID = errors.New("missing assessment ID")
	// ErrMissingQuestionnaireData is returned when the questionnaire data is missing from the request
	ErrMissingQuestionnaireData = errors.New("missing questionnaire data")
	// ErrMissingEmail is returned when the email is missing from the context
	ErrMissingEmail = errors.New("missing email")
	// ErrAssessmentResponseNotFound is returned when the assessment response is not found
	ErrAssessmentResponseNotFound = errors.New("assessment response not found")
	// ErrAssessmentResponseAlreadyCompleted is returned when trying to submit a questionnaire that has already been completed
	ErrAssessmentResponseAlreadyCompleted = errors.New("assessment response has already been completed")
	// ErrAssessmentResponseOverdue is returned when trying to access or submit a questionnaire that is past due
	ErrAssessmentResponseOverdue = errors.New("assessment response is overdue")
	// ErrAnonymousQuestionnaireDraft is returned when an anonymous questionnaire tries to save a draft
	ErrAnonymousQuestionnaireDraft = errors.New("anonymous questionnaire responses cannot be saved as drafts")
	// ErrAuthenticationRequired indicates that the user must be authenticated to perform this action
	ErrAuthenticationRequired = errors.New("authentication required")
	// ErrPasskeyEmailMismatch is returned when the passkey registration email does not match the authenticated user
	ErrPasskeyEmailMismatch = errors.New("email does not match the authenticated user")
	// ErrNoActiveImpersonationSession indicates that there is no active impersonation session
	ErrNoActiveImpersonationSession = errors.New("no active impersonation session")
	// ErrInvalidSessionID indicates that the provided session ID is invalid
	ErrInvalidSessionID = errors.New("invalid session ID")
	// ErrInsufficientPermissionsSupport indicates that the user does not have permissions to perform support impersonation
	ErrInsufficientPermissionsSupport = errors.New("insufficient permissions for support impersonation")
	// ErrInsufficientPermissionsAdmin indicates that the user does not have permissions to perform admin impersonation
	ErrInsufficientPermissionsAdmin = errors.New("insufficient permissions for admin impersonation")
	// ErrJobImpersonationAdminOnly indicates that job impersonation is only allowed for system admins
	ErrJobImpersonationAdminOnly = errors.New("job impersonation only allowed for system admins")
	// ErrInvalidImpersonationType indicates that the provided impersonation type is invalid
	ErrInvalidImpersonationType = errors.New("invalid impersonation type")
	// ErrTargetUserNotFound indicates that the target user for impersonation was not found
	ErrTargetUserNotFound = errors.New("target user not found")
	// ErrTokenManagerNotConfigured indicates that the token manager is not configured
	ErrTokenManagerNotConfigured = errors.New("token manager not configured")
	// ErrFailedToExtractSessionID indicates that the session ID could not be extracted from the token
	ErrFailedToExtractSessionID = errors.New("failed to extract session ID from token")
	// ErrSSONoOrganizationAccess indicates the user authenticated with the identity provider but is not a
	// member of the organization and was not provisioned, so they cannot be granted access to it
	ErrSSONoOrganizationAccess = errors.New("you authenticated successfully but are not a member of this organization; ask an administrator to invite you")
	// ErrSupportAccessNotConsented indicates that the organization has not consented to Openlane support access
	ErrSupportAccessNotConsented = errors.New("organization has not granted Openlane support access")
	// ErrSupportAccessNotEnabled indicates that the Openlane support access flow is not enabled in configuration
	ErrSupportAccessNotEnabled = errors.New("support access is not enabled")
	// ErrSupportInvalidCredentials indicates that the support identity email or password did not match configuration
	ErrSupportInvalidCredentials = errors.New("invalid support credentials")
	// ErrSupportFirstFactorRequired indicates that the support password factor was not completed before the callback
	ErrSupportFirstFactorRequired = errors.New("support first factor authentication required")
	// ErrSupportDomainNotAllowed indicates that the second factor individual email is not within the configured domain
	ErrSupportDomainNotAllowed = errors.New("support second factor email domain not allowed")
	// ErrSupportIDPNotConfigured indicates that the support second factor identity provider is not configured
	ErrSupportIDPNotConfigured = errors.New("support identity provider not configured")
	// ErrSupportLoginRequiresOrgAndReason indicates the support login is missing the target organization or reason
	ErrSupportLoginRequiresOrgAndReason = errors.New("support login requires a target organization and a reason")
	// ErrObjectStoreUnavailable indicates that the object store is not configured
	ErrObjectStoreUnavailable = errors.New("object store unavailable")
	// ErrDownloadTokenMissingFile indicates that the download token does not have an associated file
	ErrDownloadTokenMissingFile = errors.New("download token missing associated file")
	// ErrShareLinkVerificationFailed indicates the email or code presented for a share did not verify
	ErrShareLinkVerificationFailed = errors.New("share verification failed")
	// ErrLoginFailed is returned when login fails
	ErrLoginFailed = errors.New("login failed, please check your credentials and try again")
	// ErrUnableToVerifyToken is returned when unable to verify a token
	ErrUnableToVerifyToken = errors.New("unable to verify token, please try again")
	// errIntegrationWebhookNotConfigured is returned when the webhook registration is missing
	errIntegrationWebhookNotConfigured = errors.New("integration webhook not configured")
	// errIntegrationWebhookVerificationFailed is returned to the caller when an inbound webhook cannot be authenticated; the cause stays in the server log
	errIntegrationWebhookVerificationFailed = errors.New("integration webhook verification failed")
	// errIntegrationWebhookSecretMissing is returned when the persisted webhook has no secret token
	errIntegrationWebhookSecretMissing = errors.New("integration webhook secret is missing")
	// errIntegrationWebhookSignatureMissing is returned when the signature header is absent
	errIntegrationWebhookSignatureMissing = errors.New("integration webhook signature header missing")
	// errIntegrationWebhookSignatureMismatch is returned when the HMAC signature does not match
	errIntegrationWebhookSignatureMismatch = errors.New("integration webhook signature mismatch")
	// ErrResendWebhookDisabled is returned when resend webhook is not enabled
	ErrResendWebhookDisabled = errors.New("resend webhook is not enabled")
	// ErrResendWebhookMissingID is returned when resend webhook is missing svix-id header
	ErrResendWebhookMissingID = errors.New("resend webhook is missing svix-id header")
	// ErrInvalidState is returned when OAuth state validation fails
	ErrInvalidState = errors.New("invalid OAuth state parameter")
	// ErrMissingCode is returned when OAuth authorization code is missing
	ErrMissingCode = errors.New("missing OAuth authorization code")
	// ErrExchangeAuthCode is returned when OAuth code exchange fails
	ErrExchangeAuthCode = errors.New("failed to exchange authorization code")
	// ErrValidateToken is returned when OAuth token validation fails
	ErrValidateToken = errors.New("failed to validate OAuth token")
	// ErrInvalidStateFormat is returned when OAuth state format is invalid
	ErrInvalidStateFormat = errors.New("invalid state format")
	// ErrProviderRequired is returned when provider parameter is missing
	ErrProviderRequired = errors.New("provider parameter is required")
	// ErrIntegrationIDRequired is returned when integration ID is missing
	ErrIntegrationIDRequired = errors.New("integration ID is required")
	// ErrIntegrationNotFound is returned when the integration installation is not found
	ErrIntegrationNotFound = errors.New("integration not found")
	// ErrUnsupportedAuthType indicates the provider does not support the requested flow
	ErrUnsupportedAuthType = errors.New("provider does not support this authentication flow")
	// ErrIntegrationUserInputRequired indicates required configuration is missing for the integration
	ErrIntegrationUserInputRequired = errors.New("integration configuration is incomplete, provide the required settings before connecting")
	// ErrProviderHealthCheckFailed indicates the provider health check failed
	ErrProviderHealthCheckFailed = errors.New("provider health check failed")
	// ErrInvalidRedirectURI is returned when the redirect URI does not match the configured allowed host
	ErrInvalidRedirectURI = errors.New("invalid redirect URI")
	// ErrDevModeRequired is returned when a dev-only endpoint is called in production
	ErrDevModeRequired = errors.New("endpoint is only available in dev mode")
	// ErrIntegrationsNotConfigured is returned when the integrations runtime is nil
	ErrIntegrationsNotConfigured = errors.New("integrations runtime is not configured")
	// ErrEmailClientNotAvailable is returned when the runtime email client cannot be resolved
	ErrEmailClientNotAvailable = errors.New("runtime email client is not available")
	// ErrRecipientRequired is returned when the recipient email is missing
	ErrRecipientRequired = errors.New("recipient email is required")
	// ErrDispatcherNotFound is returned when no dispatcher matches the requested name
	ErrDispatcherNotFound = errors.New("no dispatcher found matching the requested name")
	// ErrCLIAuthorizationNotFound is returned when a CLI login request is unknown, expired, or already decided
	ErrCLIAuthorizationNotFound = errors.New("cli login request is unknown, expired, or already decided")
	// ErrCLIAuthorizationOrganizationMismatch is returned when a CLI login is approved from a session in a different organization than the one the CLI requested
	ErrCLIAuthorizationOrganizationMismatch = errors.New("cli login was requested for a different organization, switch to that organization and start the login again")
	// ErrCLIAuthorizationCodeInvalid is returned when a CLI login code is unknown, expired, or already used
	ErrCLIAuthorizationCodeInvalid = errors.New("cli login code is unknown, expired, or already used")
	// ErrCLICodeVerifierMismatch is returned when the code verifier does not match the challenge the CLI login was registered with
	ErrCLICodeVerifierMismatch = errors.New("code verifier does not match the registered code challenge")
)

var (
	// DeviceRegisteredErrCode is returned when the device is already registered
	DeviceRegisteredErrCode rout.ErrorCode = "DEVICE_REGISTERED"
	// UserExistsErrCode is returned when the user already exists
	UserExistsErrCode rout.ErrorCode = "USER_EXISTS"
	// InvalidInputErrCode is returned when the input is invalid
	InvalidInputErrCode rout.ErrorCode = "INVALID_INPUT"
)

// IsConstraintError returns true if the error resulted from a database constraint violation.
func IsConstraintError(err error) bool {
	var e *generated.ConstraintError
	return errors.As(err, &e) || IsUniqueConstraintError(err) || IsForeignKeyConstraintError(err)
}

// IsUniqueConstraintError reports if the error resulted from a DB uniqueness constraint violation.
// e.g. duplicate value in unique index.
func IsUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}

	for _, s := range []string{
		"Error 1062",                 // MySQL
		"violates unique constraint", // Postgres
		"UNIQUE constraint failed",   // SQLite
	} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}

	return false
}

// IsForeignKeyConstraintError reports if the error resulted from a database foreign-key constraint violation.
// e.g. parent row does not exist.
func IsForeignKeyConstraintError(err error) bool {
	if err == nil {
		return false
	}

	for _, s := range []string{
		"Error 1451",                      // MySQL (Cannot delete or update a parent row).
		"Error 1452",                      // MySQL (Cannot add or update a child row).
		"violates foreign key constraint", // Postgres
		"FOREIGN KEY constraint failed",   // SQLite
	} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}

	return false
}

func invalidInputError(err error) error {
	field := err.(*generated.ValidationError).Name

	return fmt.Errorf("%w: %s was invalid", ErrInvalidInput, field)
}

// InternalServerError returns a 500 Internal Server Error response with the error message
func (h *Handler) InternalServerError(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusInternalServerError)

	if err != nil && ctx != nil && ctx.Request() != nil {
		logx.FromContext(ctx.Request().Context()).Error().Err(err).Msg("handler internal server error")
	}

	// Create error response
	errorResponse := rout.ErrorResponse(safeInternalError(err))

	return ctx.JSON(http.StatusInternalServerError, errorResponse)
}

func safeInternalError(err error) error {
	if err == nil {
		return ErrProcessingRequest
	}

	if isWhitelistedInternalError(err) {
		return err
	}

	return ErrProcessingRequest
}

func isWhitelistedInternalError(err error) bool {
	switch err {
	case ErrProcessingRequest,
		ErrUnableToVerifyEmail,
		ErrObjectStoreUnavailable,
		ErrFailedToExtractSessionID:
		return true
	default:
		return false
	}
}

// Unauthorized returns a 401 Unauthorized response with the error message
func (h *Handler) Unauthorized(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusUnauthorized)

	// Create error response
	errorResponse := rout.ErrorResponse(err)

	return ctx.JSON(http.StatusUnauthorized, errorResponse)
}

// NotFound returns a 404 Not Found response with the error message
func (h *Handler) NotFound(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusNotFound)

	// Create error response
	errorResponse := rout.ErrorResponse(err)

	return ctx.JSON(http.StatusNotFound, errorResponse)
}

// BadRequest returns a 400 Bad Request response with the error message
func (h *Handler) BadRequest(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusBadRequest)

	// Create error response
	errorResponse := rout.ErrorResponse(err)

	return ctx.JSON(http.StatusBadRequest, errorResponse)
}

// BadRequestWithCode returns a 400 Bad Request response with the error message and code
func (h *Handler) BadRequestWithCode(ctx echo.Context, err error, code rout.ErrorCode) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusBadRequest)

	// Create error response
	errorResponse := rout.ErrorResponseWithCode(err, code)

	return ctx.JSON(http.StatusBadRequest, errorResponse)
}

// InvalidInput returns a 400 Bad Request response with the error message
func (h *Handler) InvalidInput(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusBadRequest)

	// Create error response
	errorResponse := rout.ErrorResponseWithCode(err, InvalidInputErrCode)

	return ctx.JSON(http.StatusBadRequest, errorResponse)
}

// Conflict returns a 409 Conflict response with the error message
func (h *Handler) Conflict(ctx echo.Context, err string, code rout.ErrorCode) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusConflict)

	// Create error response
	errorResponse := rout.ErrorResponseWithCode(err, code)

	if jsonErr := ctx.JSON(http.StatusConflict, errorResponse); jsonErr != nil {
		return jsonErr
	}

	return fmt.Errorf("%w: %v", ErrConflict, err)
}

// TooManyRequests returns a 429 Too Many Requests response with the error message
func (h *Handler) TooManyRequests(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusTooManyRequests)

	// Create error response
	errorResponse := rout.ErrorResponse(err)

	return ctx.JSON(http.StatusTooManyRequests, errorResponse)
}

// Success returns a 200 OK response with the response object
func (h *Handler) Success(ctx echo.Context, rep any) error {
	// Record metrics
	metrics.RecordHandlerResult("Success", true)

	return ctx.JSON(http.StatusOK, rep)
}

// Created returns a 201 Created response with the response object
func (h *Handler) Created(ctx echo.Context, rep any) error {
	// Record metrics
	metrics.RecordHandlerResult("Created", true)

	return ctx.JSON(http.StatusCreated, rep)
}

// SuccessBlob returns a 200 OK response with the response object as pretty-printed JSON
func (h *Handler) SuccessBlob(ctx echo.Context, rep any) error {
	// Record metrics
	metrics.RecordHandlerResult("SuccessBlob", true)

	ctx.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSONCharsetUTF8)
	ctx.Response().WriteHeader(http.StatusOK)

	encoder := json.NewEncoder(ctx.Response())
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("  ", "  ")

	return encoder.Encode(rep)
}

// Forbidden returns a 403 Forbidden response with the error message
func (h *Handler) Forbidden(ctx echo.Context, err error) error {
	// Record metrics
	metrics.RecordHandlerError(http.StatusForbidden)

	// Create error response
	errorResponse := rout.ErrorResponse(err)

	return ctx.JSON(http.StatusForbidden, errorResponse)
}

// Redirect returns a 302 Found response with the location header
func (h *Handler) Redirect(ctx echo.Context, location string) error {
	// Record metrics
	metrics.RecordHandlerResult("Redirect", true)

	return ctx.Redirect(http.StatusFound, location)
}
