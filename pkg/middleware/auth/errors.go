package auth

import (
	"errors"
)

var (
	// ErrNoClaims is returned when no claims are found on the request context
	ErrNoClaims = errors.New("no claims found on the request context")
	// ErrNoUserInfo is returned when no user info is found on the request context
	ErrNoUserInfo = errors.New("no user info found on the request context")
	// ErrUnverifiedUser is returned when the user is not verified
	ErrUnverifiedUser = errors.New("user is not verified")
	// ErrParseBearer is returned when the bearer token could not be parsed from the authorization header
	ErrParseBearer = errors.New("could not parse bearer token from authorization header")
	// ErrNoAuthorization is returned when no authorization header is found in the request
	ErrNoAuthorization = errors.New("no authorization header in request")
	// ErrNoRequest is returned when no request is found on the context
	ErrNoRequest = errors.New("no request found on the context")
	// ErrNoRefreshToken is returned when no refresh token is found on the request
	ErrNoRefreshToken = errors.New("no refresh token available on request")
	// ErrRefreshDisabled is returned when re-authentication with refresh tokens is disabled
	ErrRefreshDisabled = errors.New("re-authentication with refresh tokens disabled")
	// ErrUnableToConstructValidator is returned when the validator cannot be constructed
	ErrUnableToConstructValidator = errors.New("unable to construct validator")
	// ErrPasswordTooWeak is returned when the password is too weak
	ErrPasswordTooWeak = errors.New("password is too weak: use a combination of upper and lower case letters, numbers, and special characters")
	// ErrTokenSSORequired is returned when a token must be authorized via SSO for the organization
	ErrTokenSSORequired = errors.New("token requires SSO authorization")
	// ErrAnonymousAccessNotAllowed is returned when anonymous access is not allowed
	ErrAnonymousAccessNotAllowed = errors.New("anonymous access not allowed")
	// ErrTrustCenterWorkerRequired is returned when a trust center request lacks the worker secret
	ErrTrustCenterWorkerRequired = errors.New("trust center credentials are only accepted from the trust center")
	// ErrUnableToAuthenticateTransport is returned when unable to authenticate transport
	ErrUnableToAuthenticateTransport = errors.New("unable to authenticate transport")
	// ErrAccessGrantTokenExpired is returned when an access grant token is expired
	ErrAccessGrantTokenExpired = errors.New("this access token has expired, open the access link the trust center emailed you to create a new one")
	// ErrAccessGrantInactive is returned when the token access grant is no longer active
	ErrAccessGrantInactive = errors.New("access to this trust center is no longer active, request access from the trust center again")
	// ErrTokenRevoked is returned when a personal access or API token has been revoked
	ErrTokenRevoked = errors.New("token has been revoked")
	// ErrTokenOwnerNotActive is returned when the owner of a personal access token is not active
	ErrTokenOwnerNotActive = errors.New("token owner is not active")
	// ErrOAuthUserNotMember is returned when a personal connection's user has left the organization
	ErrOAuthUserNotMember = errors.New("the user who connected this application is no longer a member of the organization")
	// ErrOAuthObjectLimited is returned when an application limited to specific objects calls outside the GraphQL API
	ErrOAuthObjectLimited = errors.New("this application is limited to specific objects and can only use the GraphQL API")
	// ErrOAuthAppRESTWrite is returned when an application tries to change data outside the GraphQL API
	ErrOAuthAppRESTWrite = errors.New("applications can only make changes through the GraphQL API")
)
