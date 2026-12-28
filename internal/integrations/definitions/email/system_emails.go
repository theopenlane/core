package email

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"time"

	"github.com/samber/lo"
	"github.com/theopenlane/newman"
	"github.com/theopenlane/newman/render"

	"github.com/theopenlane/core/v2/internal/integrations/definitions/email/themes"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/shortlinks"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

// defaultHeader returns the standard header block used by all system emails
func defaultHeader(cfg RuntimeEmailConfig) render.HeaderBlock {
	if cfg.HeaderLogoURL == "" {
		return render.HeaderBlock{}
	}

	return render.HeaderBlock{Logo: &render.ContentIcon{Src: cfg.HeaderLogoURL, Alt: cfg.CompanyName}}
}

// baseTheme is the shared theme used by all email operations
var baseTheme = themes.Base

const (
	tcButtonColor     = brandTeal
	tcButtonTextColor = brandDarkGreen
)

// ndaApprovalRequestPath is the console path where an approver reviews pending NDA requests
const ndaApprovalRequestPath = "/trust-center/NDAs"

// JoinRequestPath is the console path where pending requests to join are reviewed
const JoinRequestPath = "/user-management/members?tab=invites"

// billingPath is the console route where an organization adds a payment method
const billingPath = "/organization-settings/billing"

// Brand palette colors sourced from the Openlane web design system (global.css)
const (
	brandDarkGreen = "#0f3d3a" // lightened from --color-brand-950 (#092a2a)
	brandTeal      = "#3fc2b4" // --color-brand-400
	brandLight100  = "#d1f6ee" // --color-brand-100
)

// heroBodyTextColor is a desaturated light tint for body text on the dark hero; softer than the mint brand tints while keeping ~10:1 contrast on brandDarkGreen
const heroBodyTextColor = "#e8f0ee"

// white is used for heading and callout text on the dark green backgrounds
const white = "#ffffff"

// applySystemBranding applies the default Openlane system email color treatment
func applySystemBranding(cfg RuntimeEmailConfig) RuntimeEmailConfig {
	cfg.HeroBackgroundColor = brandDarkGreen
	cfg.HeadingColor = white
	cfg.TextColor = heroBodyTextColor
	cfg.FooterTextColor = "#14171e"
	cfg.ButtonColor = tcButtonColor
	cfg.ButtonTextColor = tcButtonTextColor

	return cfg
}

// applyCalloutBranding applies the Openlane system email treatment for emails with a callout section
func applyCalloutBranding(cfg RuntimeEmailConfig) RuntimeEmailConfig {
	cfg.ButtonColor = tcButtonColor
	cfg.ButtonTextColor = tcButtonTextColor

	return cfg
}

// calloutStyle returns a render.Style that brands the callout box with the dark green background and white text
func calloutStyle() render.Style {
	return render.Style{
		BackgroundColor: brandDarkGreen,
		PrimaryColor:    white,
		TextColor:       white,
	}
}

// tokenQueryParam is the query parameter carrying a signed action token on product links
const tokenQueryParam = "token"

// tokenURL constructs a product URL with a query-encoded token parameter, empty when base is not an absolute http(s) URL
func tokenURL(base, path, token string) string {
	u, err := urlx.ParseAbsolute(base)
	if err != nil {
		return ""
	}

	u = u.JoinPath(path)
	u.RawQuery = url.Values{tokenQueryParam: {token}}.Encode()

	return u.String()
}

// supportEmailLink renders the support address as an explicitly styled mailto link; left as plain text, mail clients auto-link it with their default blue, which clashes on the dark hero
func supportEmailLink(cfg RuntimeEmailConfig) template.HTML {
	return template.HTML(`<a href="mailto:` + cfg.SupportEmail + `" style="color:` + brandLight100 + `;text-decoration-line:underline" target="_blank">` + cfg.SupportEmail + `</a>`) //nolint:gosec // SupportEmail is a system config value, not user input
}

// VerifyEmailRequest is the input for the email verification operation
type VerifyEmailRequest struct {
	RecipientInfo
	// Token is the email verification token appended to the verify URL
	Token string `json:"token" jsonschema:"required,description=Email verification token"`
}

// WelcomeRequest is the input for the welcome email operation
type WelcomeRequest struct {
	RecipientInfo
	// UserID identifies the new account; attached to the tracking link so clicks group by user
	UserID string `json:"user_id,omitempty" jsonschema:"description=Identifier of the new user"`
	// GetStartedURL is the console link the button points at
	GetStartedURL string `json:"getStartedURL,omitempty" jsonschema:"description=Console link the button points at"`
}

// InviteRequest is the input for the organization invite operation
type InviteRequest struct {
	RecipientInfo
	// InviterName is the name of the person who sent the invite
	InviterName string `json:"inviter_name" jsonschema:"required,description=Name of the person sending the invite"`
	// OrgName is the organization being invited to
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// Role is the invited role
	Role string `json:"role,omitempty" jsonschema:"description=Invited role"`
	// Token is the invite token appended to the invite URL
	Token string `json:"token" jsonschema:"required,description=Invite token"`
	// NewUser indicates the recipient has no existing account
	NewUser bool `json:"newUser,omitempty" jsonschema:"description=Whether the recipient has no existing account"`
}

// InviteJoinedRequest is the input for the invite-accepted notification
type InviteJoinedRequest struct {
	RecipientInfo
	// OrgName is the organization the user joined
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// OrgID identifies the joined organization
	OrgID string `json:"org_id,omitempty" jsonschema:"description=Identifier of the joined organization"`
	// GetStartedURL is the console link the button points at
	GetStartedURL string `json:"getStartedURL,omitempty" jsonschema:"description=Console link the button points at"`
}

// JoinRequestEmail is the input for notifying an organization's admins that a user asked to join
type JoinRequestEmail struct {
	RecipientInfo
	// OrgName is the organization the user asked to join
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// OrgID identifies the organization the user asked to join
	OrgID string `json:"org_id,omitempty" jsonschema:"description=Identifier of the organization"`
	// RequesterEmail is the email address of the user asking to join
	RequesterEmail string `json:"requester_email" jsonschema:"required,description=Email address of the requester"`
	// ReviewURL is the console review link the button points at
	ReviewURL string `json:"reviewURL,omitempty" jsonschema:"description=Review link the button points at"`
}

// PasswordResetEmailRequest is the input for the password reset request operation
type PasswordResetEmailRequest struct {
	RecipientInfo
	// Token is the password reset token appended to the reset URL
	Token string `json:"token" jsonschema:"required,description=Password reset token"`
}

// PasswordResetSuccessRequest is the input for the password reset confirmation operation
type PasswordResetSuccessRequest struct {
	RecipientInfo
}

// SubscribeRequest is the input for the subscription verification operation
type SubscribeRequest struct {
	RecipientInfo
	// TrustCenterBranding is the trust center's visual identity overlay; empty values fall back to the trust center button treatment on the Openlane system branding
	TrustCenterBranding
	// OrgName is the display name of the subscribing organization
	OrgName string `json:"org_name" jsonschema:"required,description=Organization display name"`
	// Token is the subscriber verification token appended to the verify URL
	Token string `json:"token" jsonschema:"required,description=Subscriber verification token"`
	// VerifyURL is the trust-center-domain confirmation link the button points at; empty falls back to the API-direct verify endpoint (organization-level subscribers with no trust center)
	VerifyURL string `json:"verifyURL,omitempty" jsonschema:"description=Trust center subscription confirmation link the button points at"`
	// UnsubscribeURL is the trust center's tokenized unsubscribe link shown in the footer; built by the caller from the trust center domain since the operation has no access to it
	UnsubscribeURL string `json:"unsubscribeURL,omitempty" jsonschema:"description=Trust center unsubscribe link shown in the footer"`
}

// VerifyBillingRequest is the input for the billing email verification operation
type VerifyBillingRequest struct {
	RecipientInfo
	// Token is the billing verification token appended to the verify URL
	Token string `json:"token" jsonschema:"required,description=Billing verification token"`
}

// TrustCenterNDARequestEmail is the input for the trust center NDA signing request
type TrustCenterNDARequestEmail struct {
	RecipientInfo
	// OrgName is the organization requesting the NDA; resolved from TrustCenterID when empty
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// RequestID is the NDA request identifier used for JWT subject construction
	RequestID string `json:"requestId,omitempty" jsonschema:"description=NDA request ID for token generation"`
	// TrustCenterID is the trust center identifier used for URL construction
	TrustCenterID string `json:"trustCenterId,omitempty" jsonschema:"description=Trust center ID for URL construction"`
	// NDAURL is the direct URL to the NDA signing page; when empty the operation constructs it from RequestID and TrustCenterID
	NDAURL string `json:"ndaUrl,omitempty" jsonschema:"description=NDA signing URL"`
}

// TrustCenterNDASignedEmail is the input for the NDA signed confirmation
type TrustCenterNDASignedEmail struct {
	RecipientInfo
	// OrgName is the organization whose NDA was signed; resolved from TrustCenterID when empty
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// TrustCenterURL is the URL to the trust center; when empty the operation constructs it with an auth token from AccessGrantID and TrustCenterID
	TrustCenterURL string `json:"trust_center_url,omitempty" jsonschema:"description=Trust center URL"`
	// AccessGrantID is the access grant the auth token is issued for
	AccessGrantID string `json:"access_grant_id,omitempty" jsonschema:"description=Access grant ID for token generation"`
	// TrustCenterID is the trust center identifier used for URL construction
	TrustCenterID string `json:"trust_center_id,omitempty" jsonschema:"description=Trust center ID for URL construction"`
	// AttachmentFilename is the filename for the signed NDA attachment
	AttachmentFilename string `json:"attachment_filename,omitempty" jsonschema:"description=Signed NDA attachment filename"`
	// AttachmentData is the raw content of the signed NDA attachment
	AttachmentData []byte `json:"attachment_data,omitempty" jsonschema:"description=Signed NDA attachment content"`
}

// TrustCenterAuthEmail is the input for trust center access authentication
type TrustCenterAuthEmail struct {
	RecipientInfo
	// OrgName is the organization whose trust center is being accessed; resolved from TrustCenterID when empty
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// AccessGrantID is the access grant the auth token is issued for
	AccessGrantID string `json:"accessGrantId,omitempty" jsonschema:"description=Access grant ID for token generation"`
	// TrustCenterID is the trust center identifier used for URL construction
	TrustCenterID string `json:"trustCenterId,omitempty" jsonschema:"description=Trust center ID for URL construction"`
	// AuthURL is the authentication URL for trust center access; when empty the operation constructs it from AccessGrantID and TrustCenterID
	AuthURL string `json:"authUrl,omitempty" jsonschema:"description=Trust center auth URL"`
	// APITokenURL is where a federal agency grant holder creates their API token; set by the operation
	APITokenURL string `json:"apiTokenUrl,omitempty" jsonschema:"description=Trust center API token URL"`
}

// TrustCenterAccessRecordEmail is the input for the access record download link
type TrustCenterAccessRecordEmail struct {
	RecipientInfo
	// OrgName is the organization name
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// RecordURL is the record download link
	RecordURL string `json:"record_url" jsonschema:"required,description=Access record download URL"`
	// ExpiresInMinutes is the link lifetime
	ExpiresInMinutes int `json:"expires_in_minutes" jsonschema:"required,description=Minutes until the link expires"`
}

// QuestionnaireAuthEmail is the input for questionnaire access authentication
type QuestionnaireAuthEmail struct {
	RecipientInfo
	// OrgName is the name of the organization sending the questionnaire; resolved from auth context when empty
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// AssessmentName is the name of the assessment/questionnaire
	AssessmentName string `json:"assessment_name" jsonschema:"required,description=Assessment name"`
	// AuthURL is the authentication URL for questionnaire access
	AuthURL string `json:"auth_url" jsonschema:"required,description=Questionnaire auth URL"`
}

// BillingEmailChangedEmail is the input for the billing email change notification
type BillingEmailChangedEmail struct {
	RecipientInfo
	// OrgName is the organization whose billing email changed
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// OldBillingEmail is the previous billing email address
	OldBillingEmail string `json:"old_billing_email" jsonschema:"required,description=Previous billing email"`
	// NewBillingEmail is the new billing email address
	NewBillingEmail string `json:"new_billing_email" jsonschema:"required,description=New billing email"`
	// ChangedAt is the timestamp of the change
	ChangedAt time.Time `json:"changed_at" jsonschema:"required,description=Timestamp of the change"`
}

// OrgDeletionNoticeEmail is the input for the organization deletion notice operation
type OrgDeletionNoticeEmail struct {
	RecipientInfo
	// OrgName is the name of the organization scheduled for deletion
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// DeletionDate is the date the organization will be deleted
	DeletionDate time.Time `json:"deletion_date" jsonschema:"required,description=Scheduled deletion date"`
	// OrgID identifies the organization scheduled for deletion
	OrgID string `json:"org_id,omitempty" jsonschema:"description=Identifier of the organization scheduled for deletion"`
	// BillingURL is the console billing link the button points at
	BillingURL string `json:"billingURL,omitempty" jsonschema:"description=Billing link the button points at"`
}

// ShareLinkCodeEmail is the input for the share link verification code sent to a recipient-bound share
type ShareLinkCodeEmail struct {
	RecipientInfo
	// OrgName is the name of the organization sharing the file
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// ShareName is the display name of the share link, when it has one
	ShareName string `json:"share_name,omitempty" jsonschema:"description=Share link name"`
	// Code is the verification code the recipient enters on the share landing page
	Code string `json:"code" jsonschema:"required,description=Verification code"`
	// ExpiresInMinutes is how long the code stays valid
	ExpiresInMinutes int `json:"expires_in_minutes" jsonschema:"required,description=Minutes until the code expires"`
}

// ShareLinkEmail is the input for the share link sent to each recipient a share is bound to
type ShareLinkEmail struct {
	RecipientInfo
	// OrgName is the name of the organization sharing the file
	OrgName string `json:"org_name,omitempty" jsonschema:"description=Organization name"`
	// ShareName is the display name of the share link, when it has one
	ShareName string `json:"share_name,omitempty" jsonschema:"description=Share link name"`
	// URL is the share URL the recipient opens to verify their address and download
	URL string `json:"url" jsonschema:"required,description=Share URL"`
}

// TrustCenterNDAApprovalRequestEmail is the input for notifying the organization's designated approver that an NDA request is pending approval
type TrustCenterNDAApprovalRequestEmail struct {
	RecipientInfo
	// OrgName is the organization whose trust center received the NDA request
	OrgName string `json:"org_name" jsonschema:"required,description=Organization name"`
	// RequesterName is the name of the person requesting access
	RequesterName string `json:"requester_name,omitempty" jsonschema:"description=Name of the requester"`
	// RequesterEmail is the email address of the person requesting access
	RequesterEmail string `json:"requester_email" jsonschema:"required,description=Email address of the requester"`
	// OrgID identifies the organization whose trust center received the request
	OrgID string `json:"org_id,omitempty" jsonschema:"description=Identifier of the organization that owns the trust center"`
	// ReviewURL is the console review link the button points at
	ReviewURL string `json:"reviewURL,omitempty" jsonschema:"description=Review link the button points at"`
}

var (
	VerifyEmailOp          = types.OperationPayloadOf[VerifyEmailRequest]() //nolint:revive
	WelcomeOp              = types.OperationPayloadOf[WelcomeRequest]()
	InviteOp               = types.OperationPayloadOf[InviteRequest]()
	InviteJoinedOp         = types.OperationPayloadOf[InviteJoinedRequest]()
	JoinRequestOp          = types.OperationPayloadOf[JoinRequestEmail]()
	ResetRequestOp         = types.OperationPayloadOf[PasswordResetEmailRequest]() //nolint:revive
	ResetSuccessOp         = types.OperationPayloadOf[PasswordResetSuccessRequest]()
	SubscribeOp            = types.OperationPayloadOf[SubscribeRequest]()
	VerifyBillingOp        = types.OperationPayloadOf[VerifyBillingRequest]()
	TCNDARequestOp         = types.OperationPayloadOf[TrustCenterNDARequestEmail]()         //nolint:revive
	TCNDASignedOp          = types.OperationPayloadOf[TrustCenterNDASignedEmail]()          //nolint:revive
	TCAuthOp               = types.OperationPayloadOf[TrustCenterAuthEmail]()               //nolint:revive
	TCAccessRecordOp       = types.OperationPayloadOf[TrustCenterAccessRecordEmail]()       //nolint:revive
	QuestionnaireAuthOp    = types.OperationPayloadOf[QuestionnaireAuthEmail]()             //nolint:revive
	BillingEmailChangedOp  = types.OperationPayloadOf[BillingEmailChangedEmail]()           //nolint:revive
	OrgDeletionNoticeOp    = types.OperationPayloadOf[OrgDeletionNoticeEmail]()             //nolint:revive
	TCNDAApprovalRequestOp = types.OperationPayloadOf[TrustCenterNDAApprovalRequestEmail]() //nolint:revive
	ShareLinkCodeOp        = types.OperationPayloadOf[ShareLinkCodeEmail]()                 //nolint:revive
	ShareLinkOp            = types.OperationPayloadOf[ShareLinkEmail]()                     //nolint:revive
)

var _ = RegisterEmailOperation(Operation[VerifyEmailRequest]{
	Op: VerifyEmailOp, Theme: baseTheme,
	Description: "System email prompting a new user to verify their email address",
	Subject: func(cfg RuntimeEmailConfig, _ VerifyEmailRequest) string {
		return "Please verify your email address to login to " + cfg.CompanyName
	},
	Build: func(cfg RuntimeEmailConfig, req VerifyEmailRequest) render.ContentBody {
		verifyURL := tokenURL(cfg.ProductURL, "/verify", req.Token)

		return render.ContentBody{
			Preheader: "Verify Your Email Address",
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "Verify Your Email Address",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"Before you get started, let's make sure it's really you.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Confirm Email", Link: verifyURL},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ VerifyEmailRequest) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[WelcomeRequest]{
	Op: WelcomeOp, Theme: baseTheme,
	Description: "System welcome email delivered after account signup",
	Subject: func(cfg RuntimeEmailConfig, _ WelcomeRequest) string {
		return "Welcome to " + cfg.CompanyName + "!"
	},
	PreHook: func(ctx context.Context, req types.OperationRequest, cfg RuntimeEmailConfig, input *WelcomeRequest) error {
		if input.GetStartedURL != "" {
			return nil
		}

		input.GetStartedURL = trackingLink(ctx, req, cfg.ProductURL, shortlinks.Metadata{Purpose: shortlinks.PurposeWelcome, UserID: input.UserID, RecipientEmail: linkRecipient(input.RecipientInfo)}, "")

		return nil
	},
	Build: func(cfg RuntimeEmailConfig, req WelcomeRequest) render.ContentBody {
		return render.ContentBody{
			Preheader: "We're thrilled to have you here!",
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "Ready to get started?",
			Callout: &render.Callout{
				Title: "Here's how to get started:",
				Style: calloutStyle(),
				Items: []template.HTML{
					"Go through our onboarding process to get a personalized experience",
					"Setup a test program to see all the features our platform has to offer",
					"Checkout our " + render.LinkWithColor(cfg.DocsURL+"/docs/platform/quickstartguide", "quickstart guide", brandLight100) + " for helpful resources",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Get Started", Link: cmp.Or(req.GetStartedURL, cfg.ProductURL)},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ WelcomeRequest) RuntimeEmailConfig {
		return applyCalloutBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[InviteRequest]{
	Op: InviteOp, Theme: baseTheme,
	Description: "System email inviting a user to join an organization",
	Subject: func(cfg RuntimeEmailConfig, req InviteRequest) string {
		return "Join Your Teammate " + req.InviterName + " on " + cfg.CompanyName + "!"
	},
	Build: func(cfg RuntimeEmailConfig, req InviteRequest) render.ContentBody {
		inviteURL := tokenURL(cfg.ProductURL, "/invite", req.Token) + "&email=" + url.QueryEscape(req.Email)
		if req.NewUser {
			inviteURL += "&new=true"
		}
		inviteIntro := req.InviterName + " has invited you to collaborate in " + cfg.CompanyName + ", as part of the " + req.OrgName + " organization"
		if req.Role != "" {
			inviteIntro += " with the role of " + req.Role
		}
		inviteIntro += "."

		return render.ContentBody{
			Preheader: "You've been invited to join " + cfg.CompanyName,
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "You've been invited to join " + cfg.CompanyName + "!",
			Intros: render.IntrosBlock{
				Paragraphs: []string{inviteIntro},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Accept Invite", Link: inviteURL},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ InviteRequest) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[InviteJoinedRequest]{
	Op: InviteJoinedOp, Theme: baseTheme,
	Description: "System notification confirming an invited user has joined an organization",
	Subject: func(cfg RuntimeEmailConfig, _ InviteJoinedRequest) string {
		return "You've been added to an Organization on " + cfg.CompanyName
	},
	PreHook: func(ctx context.Context, req types.OperationRequest, cfg RuntimeEmailConfig, input *InviteJoinedRequest) error {
		if input.GetStartedURL != "" {
			return nil
		}

		input.GetStartedURL = trackingLink(ctx, req, cfg.ProductURL, shortlinks.Metadata{Purpose: shortlinks.PurposeOrgInviteJoined, OrganizationID: input.OrgID, RecipientEmail: linkRecipient(input.RecipientInfo)}, "")

		return nil
	},
	Build: func(cfg RuntimeEmailConfig, req InviteJoinedRequest) render.ContentBody {
		return render.ContentBody{
			Preheader: "You're now a part of the " + req.OrgName + " organization on " + cfg.CompanyName,
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "You're now a part of the " + req.OrgName + " organization",
			Callout: &render.Callout{
				Title: "Some tips:",
				Style: calloutStyle(),
				Items: []template.HTML{
					"You can switch between organizations by clicking the avatar in the lower left hand menu",
					"You can change which organization you're logged into by default by going to User Settings, also in the left-side nav of the console",
					"Checkout our " + render.LinkWithColor(cfg.DocsURL, "quickstart guide", brandLight100) + " for helpful resources",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Get Started", Link: cmp.Or(req.GetStartedURL, cfg.ProductURL)},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ InviteJoinedRequest) RuntimeEmailConfig {
		return applyCalloutBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[JoinRequestEmail]{
	Op: JoinRequestOp, Theme: baseTheme,
	Description: "System email notifying an organization's admins that a user asked to join",
	Subject: func(cfg RuntimeEmailConfig, req JoinRequestEmail) string {
		return "Request to join " + req.OrgName + " on " + cfg.CompanyName
	},
	PreHook: func(ctx context.Context, req types.OperationRequest, cfg RuntimeEmailConfig, input *JoinRequestEmail) error {
		if input.ReviewURL != "" {
			return nil
		}

		input.ReviewURL = trackingLink(ctx, req, cfg.ProductURL+JoinRequestPath, shortlinks.Metadata{Purpose: shortlinks.PurposeOrgJoinRequest, OrganizationID: input.OrgID, RecipientEmail: linkRecipient(input.RecipientInfo)}, "")

		return nil
	},
	Build: func(cfg RuntimeEmailConfig, req JoinRequestEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: req.RequesterEmail + " asked to join " + req.OrgName,
			Header:    defaultHeader(cfg),
			Title:     "Request to join " + req.OrgName,
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					req.RequesterEmail + " has a verified email address on one of your allowed domains and asked to join your organization.",
					"No one is added until the request is approved. If you do not recognize this person, decline the request.",
				},
			},
			Dictionary: render.Dictionary{
				Cells: []render.Cell{
					{Key: "Organization", Value: req.OrgName},
					{Key: "Requester", Value: req.RequesterEmail},
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Review Request", Link: cmp.Or(req.ReviewURL, cfg.ProductURL+JoinRequestPath)},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ JoinRequestEmail) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[PasswordResetEmailRequest]{
	Op: ResetRequestOp, Theme: baseTheme,
	Description: "System email delivering a password reset link to a user",
	Subject: func(cfg RuntimeEmailConfig, _ PasswordResetEmailRequest) string {
		return cfg.CompanyName + " Password Reset - Action Required"
	},
	Build: func(cfg RuntimeEmailConfig, req PasswordResetEmailRequest) render.ContentBody {
		resetURL := tokenURL(cfg.ProductURL, "/password-reset", req.Token)

		return render.ContentBody{
			Preheader: "Reset your " + cfg.CompanyName + " password",
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "Reset your " + cfg.CompanyName + " password",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"We received a request to reset your " + cfg.CompanyName + " password.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Password Reset", Link: resetURL},
			}},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ PasswordResetEmailRequest) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[PasswordResetSuccessRequest]{
	Op: ResetSuccessOp, Theme: baseTheme,
	Description: "System email confirming a successful password reset",
	Subject: func(cfg RuntimeEmailConfig, _ PasswordResetSuccessRequest) string {
		return cfg.CompanyName + " Password Reset Confirmation"
	},
	Build: func(cfg RuntimeEmailConfig, req PasswordResetSuccessRequest) render.ContentBody {
		return render.ContentBody{
			Preheader: "Your " + cfg.CompanyName + " password has been reset",
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "Your " + cfg.CompanyName + " password has been reset",
			Intros: render.IntrosBlock{
				Unsafe: []template.HTML{
					"If you didn't request a password reset, please contact our support team right away at " + supportEmailLink(cfg) + ". Keeping your account secure is our top priority.",
				},
			},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ PasswordResetSuccessRequest) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[SubscribeRequest]{
	Op: SubscribeOp, Theme: baseTheme,
	Description: "System email asking a trust center subscriber to confirm their email address",
	Subject: func(cfg RuntimeEmailConfig, req SubscribeRequest) string {
		return "Confirm your subscription to " + subscribeOrgName(cfg, req) + " updates"
	},
	Build: func(cfg RuntimeEmailConfig, req SubscribeRequest) render.ContentBody {
		verifyURL := req.VerifyURL
		if verifyURL == "" {
			verifyURL = tokenURL(cfg.APIURL, "/v1/subscribe/verify", req.Token)
		}
		orgName := subscribeOrgName(cfg, req)

		return render.ContentBody{
			Preheader: "Confirm your email to start receiving " + orgName + " trust center updates.",
			Name:      req.FirstName,
			Title:     "Confirm your subscription",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"Once confirmed, we'll let you know whenever the trust center is updated - new posts, document changes, and subprocessor updates.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Confirm subscription", Link: verifyURL},
			}},
			Outros: render.OutrosBlock{
				Paragraphs: []string{
					"If you didn't request this subscription, you won't receive any further messages.",
				},
			},
		}
	},
	Config: func(cfg RuntimeEmailConfig, req SubscribeRequest) RuntimeEmailConfig {
		cfg.ButtonColor = tcButtonColor
		cfg.ButtonTextColor = tcButtonTextColor

		return trustCenterEmailConfig(cfg, req.TrustCenterBranding, req.UnsubscribeURL)
	},
})

// subscribeOrgName returns the display name of the trust center the recipient subscribed to, falling back to the system company name when the caller did not supply one
func subscribeOrgName(cfg RuntimeEmailConfig, req SubscribeRequest) string {
	if req.OrgName != "" {
		return req.OrgName
	}

	return cfg.CompanyName
}

var _ = RegisterEmailOperation(Operation[VerifyBillingRequest]{
	Op: VerifyBillingOp, Theme: baseTheme,
	Description: "System email prompting verification of the billing email on file",
	Subject: func(cfg RuntimeEmailConfig, _ VerifyBillingRequest) string {
		return "Please verify the billing email for " + cfg.CompanyName + " to ensure your account stays up to date"
	},
	Build: func(cfg RuntimeEmailConfig, req VerifyBillingRequest) render.ContentBody {
		verifyURL := tokenURL(cfg.ProductURL, "/billing/verify", req.Token)

		return render.ContentBody{
			Preheader: "Verify Your Billing Email Address",
			Header:    defaultHeader(cfg),
			Name:      req.FirstName,
			Title:     "Verify Your Billing Email Address",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"You're receiving this because the billing contact for your " + cfg.CompanyName + " account was just updated.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Confirm Billing Email", Link: verifyURL},
			}},
			Outros: render.OutrosBlock{
				Unsafe: []template.HTML{
					"If you run into any issues, feel free to reach out at " + supportEmailLink(cfg) + ".",
				},
			},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ VerifyBillingRequest) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[TrustCenterNDARequestEmail]{
	Op: TCNDARequestOp, Theme: baseTheme,
	Description: "System email sending a requester the link that confirms their trust center access request and, when an agreement is required, opens it to sign",
	PreHook:     resolveTrustCenterNDARequestFields,
	Subject: func(_ RuntimeEmailConfig, req TrustCenterNDARequestEmail) string {
		return req.OrgName + " Trust Center Access Request"
	},
	Build: func(cfg RuntimeEmailConfig, req TrustCenterNDARequestEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: "Confirm your request to access " + req.OrgName + "'s Trust Center",
			Header:    defaultHeader(cfg),
			Title:     "You requested access to " + req.OrgName + "'s Trust Center",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"Confirm your email address to continue your request. If a document you requested requires a signed agreement, you can review and sign it on the next page.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Continue Request", Link: req.NDAURL, Color: tcButtonColor, TextColor: tcButtonTextColor},
			}},
		}
	},
})

var _ = RegisterEmailOperation(Operation[TrustCenterNDASignedEmail]{
	Op: TCNDASignedOp, Theme: baseTheme,
	Description: "System email confirming a signed NDA and attaching the signed copy",
	PreHook:     resolveTrustCenterNDASignedFields,
	Subject: func(_ RuntimeEmailConfig, req TrustCenterNDASignedEmail) string {
		return req.OrgName + " Trust Center NDA Signed"
	},
	Build: func(cfg RuntimeEmailConfig, req TrustCenterNDASignedEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: "Your NDA with " + req.OrgName + " is complete — access granted",
			Header:    defaultHeader(cfg),
			Title:     "Your NDA with " + req.OrgName + " has been signed",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"You now have access to " + req.OrgName + "'s protected Trust Center documents.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Visit Trust Center", Link: req.TrustCenterURL, Color: tcButtonColor, TextColor: tcButtonTextColor},
			}},
		}
	},
	MessageOptions: func(_ RuntimeEmailConfig, req TrustCenterNDASignedEmail) []newman.MessageOption {
		if req.AttachmentFilename == "" || len(req.AttachmentData) == 0 {
			return nil
		}

		return []newman.MessageOption{
			newman.WithAttachment(newman.NewAttachment(req.AttachmentFilename, req.AttachmentData)),
		}
	},
})

var _ = RegisterEmailOperation(Operation[TrustCenterAuthEmail]{
	Op: TCAuthOp, Theme: baseTheme,
	Description: "System email delivering a time-limited authentication link to a trust center",
	PreHook:     resolveTrustCenterAuthFields,
	Subject: func(_ RuntimeEmailConfig, req TrustCenterAuthEmail) string {
		return "Access " + req.OrgName + "'s Trust Center"
	},
	Build: func(cfg RuntimeEmailConfig, req TrustCenterAuthEmail) render.ContentBody {
		body := render.ContentBody{
			Preheader: "Your secure link to " + req.OrgName + "'s Trust Center",
			Header:    defaultHeader(cfg),
			Title:     "Access " + req.OrgName + "'s Trust Center",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"Use this link to open the protected documents you have access to in " + req.OrgName + "'s Trust Center.",
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Access Trust Center", Link: req.AuthURL, Color: tcButtonColor, TextColor: tcButtonTextColor},
			}},
		}

		if req.APITokenURL != "" {
			body.Actions = append(body.Actions, render.Action{
				Instructions: "To read the same documents and your access record from your own systems, create your API token.",
				Button:       render.Button{Text: "Get API Token", Link: req.APITokenURL, Color: tcButtonColor, TextColor: tcButtonTextColor},
			})
		}

		return body
	},
})

var _ = RegisterEmailOperation(Operation[TrustCenterAccessRecordEmail]{
	Op: TCAccessRecordOp, Theme: baseTheme,
	Description: "System email delivering a time-limited link to download the record of the recipient's own access to a trust center",
	Subject: func(_ RuntimeEmailConfig, req TrustCenterAccessRecordEmail) string {
		return "Your record of access to " + req.OrgName + "'s Trust Center"
	},
	Build: func(cfg RuntimeEmailConfig, req TrustCenterAccessRecordEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: "Download the record of your access to " + req.OrgName + "'s Trust Center",
			Header:    defaultHeader(cfg),
			Title:     "Your record of access to " + req.OrgName + "'s Trust Center",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"A record of the access this email address had to " + req.OrgName + "'s Trust Center was requested. Use this link to download it.",
				},
			},
			Actions: []render.Action{{
				Instructions: "This link expires in " + strconv.Itoa(req.ExpiresInMinutes) + " minutes. If you did not request it, you can ignore this email.",
				Button:       render.Button{Text: "Download Access Record", Link: req.RecordURL, Color: tcButtonColor, TextColor: tcButtonTextColor},
			}},
		}
	},
})

var _ = RegisterEmailOperation(Operation[TrustCenterNDAApprovalRequestEmail]{
	Op: TCNDAApprovalRequestOp, Theme: baseTheme,
	Description: "System email notifying a designated approver that a trust center NDA request is pending approval",
	Subject: func(cfg RuntimeEmailConfig, _ TrustCenterNDAApprovalRequestEmail) string {
		return "Trust Center NDA Request Pending Approval in " + cfg.CompanyName
	},
	PreHook: func(ctx context.Context, req types.OperationRequest, cfg RuntimeEmailConfig, input *TrustCenterNDAApprovalRequestEmail) error {
		if input.ReviewURL != "" {
			return nil
		}

		input.ReviewURL = trackingLink(ctx, req, cfg.ProductURL+ndaApprovalRequestPath, shortlinks.Metadata{Purpose: shortlinks.PurposeTrustCenterNDAApproval, OrganizationID: input.OrgID, RecipientEmail: linkRecipient(input.RecipientInfo)}, "")

		return nil
	},
	Build: func(cfg RuntimeEmailConfig, req TrustCenterNDAApprovalRequestEmail) render.ContentBody {
		requester := req.RequesterEmail
		if req.RequesterName != "" {
			requester = req.RequesterName + " (" + req.RequesterEmail + ")"
		}

		return render.ContentBody{
			Preheader: "An NDA request is pending approval for " + req.OrgName + "'s Trust Center",
			Header:    defaultHeader(cfg),
			Title:     "NDA request pending approval",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"A new request to access protected Trust Center materials is pending your approval.",
				},
			},
			Dictionary: render.Dictionary{
				Cells: []render.Cell{
					{Key: "Organization", Value: req.OrgName},
					{Key: "Requester", Value: requester},
				},
			},
			Actions: []render.Action{{
				Button: render.Button{
					Text:      "Review NDA Request",
					Link:      cmp.Or(req.ReviewURL, cfg.ProductURL+ndaApprovalRequestPath),
					Color:     tcButtonColor,
					TextColor: tcButtonTextColor,
				},
			}},
		}
	},
})

var questionnaireAuthEmail = RegisterEmailOperation(Operation[QuestionnaireAuthEmail]{
	Op: QuestionnaireAuthOp, Theme: baseTheme,
	Description: "System email delivering a time-limited authentication link to a questionnaire",
	PreHook:     resolveQuestionnaireOrgName,
	SystemKeys:  payloadKeys[QuestionnaireAuthEmail](),
	Subject: func(_ RuntimeEmailConfig, req QuestionnaireAuthEmail) string {
		return defaultQuestionnaireContent(req).Subject
	},
	Build: func(cfg RuntimeEmailConfig, req QuestionnaireAuthEmail) render.ContentBody {
		return questionnaireBody(cfg, req, defaultQuestionnaireContent(req))
	},
	MessageOptions: func(cfg RuntimeEmailConfig, _ QuestionnaireAuthEmail) []newman.MessageOption {
		return questionnaireFromOption(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[BillingEmailChangedEmail]{
	Op: BillingEmailChangedOp, Theme: baseTheme,
	Description: "System notification confirming a change to the billing email on file",
	Subject: func(_ RuntimeEmailConfig, req BillingEmailChangedEmail) string {
		return "Billing Email Changed for " + req.OrgName
	},
	Build: func(cfg RuntimeEmailConfig, req BillingEmailChangedEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: "Billing Email Changed",
			Header:    defaultHeader(cfg),
			Title:     "Billing Email Changed",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"The billing email for " + req.OrgName + " has been changed.",
				},
			},
			Dictionary: render.Dictionary{
				Cells: []render.Cell{
					{Key: "Previous email", Value: req.OldBillingEmail},
					{Key: "New email", Value: req.NewBillingEmail},
					{Key: "Time of action", Value: req.ChangedAt.Format("January 2, 2006 at 3:04 PM MST")},
				},
			},
			Outros: render.OutrosBlock{
				Unsafe: []template.HTML{
					"If you did not make this change, please contact our support team immediately at " + supportEmailLink(cfg) + ".",
				},
			},
		}
	},
	Config: func(cfg RuntimeEmailConfig, _ BillingEmailChangedEmail) RuntimeEmailConfig {
		return applySystemBranding(cfg)
	},
})

var _ = RegisterEmailOperation(Operation[OrgDeletionNoticeEmail]{
	Op: OrgDeletionNoticeOp, Theme: baseTheme,
	Description: "System notification that an organization has been scheduled for deletion due to missing payment method",
	Subject: func(_ RuntimeEmailConfig, req OrgDeletionNoticeEmail) string {
		return fmt.Sprintf("Organization Deletion Notice for %s", req.OrgName)
	},
	PreHook: func(ctx context.Context, req types.OperationRequest, cfg RuntimeEmailConfig, input *OrgDeletionNoticeEmail) error {
		if input.BillingURL != "" {
			return nil
		}

		input.BillingURL = trackingLink(ctx, req, cfg.ProductURL+billingPath, shortlinks.Metadata{Purpose: shortlinks.PurposeOrgDeletionNotice, OrganizationID: input.OrgID, RecipientEmail: linkRecipient(input.RecipientInfo)}, "")

		return nil
	},
	Build: func(cfg RuntimeEmailConfig, req OrgDeletionNoticeEmail) render.ContentBody {
		return render.ContentBody{
			Preheader: "Your organization " + req.OrgName + " has been scheduled for deletion",
			Header:    defaultHeader(cfg),
			Title:     "Organization Deletion Notice",
			Intros: render.IntrosBlock{
				Paragraphs: []string{
					"Your organization " + req.OrgName + " has been scheduled for deletion.",
				},
			},
			Dictionary: render.Dictionary{
				Cells: []render.Cell{
					{Key: "Scheduled deletion date", Value: req.DeletionDate.Format("January 2, 2006")},
				},
			},
			Actions: []render.Action{{
				Button: render.Button{Text: "Add Payment Method", Link: cmp.Or(req.BillingURL, cfg.ProductURL+billingPath), Color: tcButtonColor, TextColor: tcButtonTextColor},
			}},
			Outros: render.OutrosBlock{
				Paragraphs: []string{
					"To keep your organization, add a payment method before the scheduled deletion date.",
					"If you believe this was done in error, please contact our support team immediately at " + cfg.SupportEmail + ".",
				},
			},
		}
	},
})

var shareLinkCodeEmail = RegisterEmailOperation(Operation[ShareLinkCodeEmail]{
	Op: ShareLinkCodeOp, Theme: baseTheme,
	Description: "System email delivering the verification code for a share link bound to the recipient's email address",
	Subject: func(_ RuntimeEmailConfig, req ShareLinkCodeEmail) string {
		return defaultShareLinkCodeContent(req).Subject
	},
	Build: func(cfg RuntimeEmailConfig, req ShareLinkCodeEmail) render.ContentBody {
		return shareLinkCodeBody(cfg, req, defaultShareLinkCodeContent(req))
	},
})

var shareLinkEmail = RegisterEmailOperation(Operation[ShareLinkEmail]{
	Op: ShareLinkOp, Theme: baseTheme,
	Description: "System email delivering a share link to a recipient the share is bound to",
	Subject: func(_ RuntimeEmailConfig, req ShareLinkEmail) string {
		return defaultShareLinkContent(req).Subject
	},
	Build: func(cfg RuntimeEmailConfig, req ShareLinkEmail) render.ContentBody {
		return shareLinkBody(cfg, req, defaultShareLinkContent(req), BrandOverrides{})
	},
})

// shareLinkSender names who shared the file in a share link email
func shareLinkSender(orgName string) string {
	return cmp.Or(orgName, "an Openlane organization")
}

// shareLinkSubject names what was shared in a share link email
func shareLinkSubject(shareName string) string {
	if shareName != "" {
		return strconv.Quote(shareName)
	}

	return "the shared file"
}

// AllEmailOperations returns all system email operation registrations for wiring into the builder
func AllEmailOperations() []types.OperationRegistration {
	return lo.Map(dispatchers, func(d Dispatcher, _ int) types.OperationRegistration {
		return d.Registration()
	})
}

// CustomerSelectableDispatchers returns the dispatchers explicitly marked as customer-selectable
func CustomerSelectableDispatchers() []Dispatcher {
	return lo.Filter(dispatchers, func(d Dispatcher, _ int) bool {
		cs := d.Registration().CustomerSelectable
		return cs != nil && *cs
	})
}

// DispatcherByKey resolves a registered email dispatcher by its catalog key
func DispatcherByKey(key string) (Dispatcher, bool) {
	d, ok := dispatcherIndex[key]

	return d, ok
}
