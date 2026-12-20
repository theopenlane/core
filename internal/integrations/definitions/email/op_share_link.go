package email

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"

	"entgo.io/ent/dialect/sql"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/newman/render"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/emailtemplate"
	"github.com/theopenlane/core/v2/internal/integrations/templatekit"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

const (
	// shareLinkButtonText is the call-to-action label of the share link email when a template leaves its own blank
	shareLinkButtonText = "Open Share"
	// shareLinkForwardNotice is shown beside the share link button in every share link email
	shareLinkForwardNotice = "This link is addressed to you. Do not forward it."
	// shareLinkNameFallback is the template expression naming what was shared when the share link is unnamed
	shareLinkNameFallback = "{{ .shareName | default `the shared file` }}"
)

// ShareLinkAccessRequest is the customer-selectable catalog entry for the email delivering a share link
// the share URL, recipient and share fields are set per send and excluded from the authorable schema
type ShareLinkAccessRequest struct {
	ShareLinkEmail `jsonschema:"-"`
	MessageContent
	BrandOverrides
}

// ShareLinkCodeAccessRequest is the customer-selectable catalog entry for the share link verification code email
// the code, recipient and share fields are set per send and excluded from the authorable schema
type ShareLinkCodeAccessRequest struct {
	ShareLinkCodeEmail `jsonschema:"-"`
	MessageContent
	BrandOverrides
}

// SendShareLinkRequest is the operation config for emailing a share link to one recipient it is bound to
type SendShareLinkRequest struct {
	// OwnerID is the organization owning the share link, whose share link template is used when it has one
	OwnerID string `json:"ownerId" jsonschema:"required,description=Organization owner ID"`
	ShareLinkEmail
}

// SendShareLinkCodeRequest is the operation config for emailing a share link verification code
type SendShareLinkCodeRequest struct {
	// OwnerID is the organization owning the share link, whose verification code template is used when it has one
	OwnerID string `json:"ownerId" jsonschema:"required,description=Organization owner ID"`
	ShareLinkCodeEmail
}

var (
	// ShareLinkAccessOp is the typed operation ref used for catalog dispatch of the share link email
	ShareLinkAccessOp = types.OperationPayloadOf[ShareLinkAccessRequest]()
	// ShareLinkCodeAccessOp is the typed operation ref used for catalog dispatch of the share link verification code email
	ShareLinkCodeAccessOp = types.OperationPayloadOf[ShareLinkCodeAccessRequest]()
	// SendShareLinkOp is the operation ref for emailing a share link through the organization's template or the system email
	SendShareLinkOp = types.OperationPayloadOf[SendShareLinkRequest]().Handles(sendShareLink).Policy(types.ExecutionPolicy{SkipRunRecord: true})
	// SendShareLinkCodeOp is the operation ref for emailing a share link verification code through the organization's template or the system email
	SendShareLinkCodeOp = types.OperationPayloadOf[SendShareLinkCodeRequest]().Handles(sendShareLinkCode).Policy(types.ExecutionPolicy{SkipRunRecord: true})
)

// shareLinkTemplateKeys are the catalog keys of the customer-selectable share link emails
var shareLinkTemplateKeys = []string{ShareLinkAccessOp.Name(), ShareLinkCodeAccessOp.Name()}

// shareLinkVariables are the share fields exposed to authors of both share link templates
var shareLinkVariables = []OperationVariable{
	{Name: "orgName", Description: "Name of the organization sharing the files", PayloadKey: "org_name"},
	{Name: "shareName", Description: "Name of the share link, empty when it is unnamed", PayloadKey: "share_name"},
}

// shareLinkUISchema carries only UI hints that JSON Schema cannot express
var shareLinkUISchema = json.RawMessage(`{
  "intros": {"items": {"ui:widget": "textarea"}}
}`)

// shareLinkCodeUISchema hides the button label, since the verification code email has no button
var shareLinkCodeUISchema = json.RawMessage(`{
  "intros": {"items": {"ui:widget": "textarea"}},
  "buttonText": {"ui:widget": "hidden"}
}`)

// defaultShareLinkContent returns the system wording of the share link email
func defaultShareLinkContent(req ShareLinkEmail) MessageContent {
	headline := shareLinkSender(req.OrgName) + " shared a file with you"

	return MessageContent{
		Subject:    headline,
		Preheader:  headline,
		Title:      headline,
		Intros:     []string{"Open the share page and enter this email address to receive a verification code and download " + shareLinkSubject(req.ShareName) + "."},
		ButtonText: shareLinkButtonText,
	}
}

// defaultShareLinkCodeContent returns the system wording of the share link verification code email
func defaultShareLinkCodeContent(req ShareLinkCodeEmail) MessageContent {
	sender := shareLinkSender(req.OrgName)

	return MessageContent{
		Subject:   "Your verification code for a file shared by " + sender,
		Preheader: "Your verification code for a file shared by " + sender,
		Title:     sender + " shared a file with you",
		Intros:    []string{"Enter the code below on the share page to verify this email address and download " + shareLinkSubject(req.ShareName) + "."},
	}
}

// shareLinkAccessExample seeds the editor and preview with wording that names the organization and the share
var shareLinkAccessExample = ShareLinkAccessRequest{
	Email: "jordan.avery@example.com", FirstName: "Jordan", LastName: "Avery",
	OrgName:   "Acme Security",
	ShareName: "Audit evidence",
	URL:       "https://example.com/share",
	MessageContent: MessageContent{
		Subject:    "{{ .orgName }} shared a file with you",
		Preheader:  "{{ .orgName }} shared a file with you",
		Title:      "{{ .orgName }} shared a file with you",
		Intros:     []string{"Open the share page and enter this email address to receive a verification code and download " + shareLinkNameFallback + "."},
		ButtonText: shareLinkButtonText,
	},
}

// shareLinkCodeAccessExample seeds the editor and preview with wording that names the organization and the share
var shareLinkCodeAccessExample = ShareLinkCodeAccessRequest{
	Email: "jordan.avery@example.com", FirstName: "Jordan", LastName: "Avery",
	OrgName:          "Acme Security",
	ShareName:        "Audit evidence",
	Code:             "123456",
	ExpiresInMinutes: 10, //nolint:mnd
	MessageContent: MessageContent{
		Subject:   "Your verification code for a file shared by {{ .orgName }}",
		Preheader: "Your verification code for a file shared by {{ .orgName }}",
		Title:     "{{ .orgName }} shared a file with you",
		Intros:    []string{"Enter the code below on the share page to verify this email address and download " + shareLinkNameFallback + "."},
	},
}

var shareLinkAccess = RegisterEmailOperation(Operation[ShareLinkAccessRequest]{
	Op:                 ShareLinkAccessOp,
	Theme:              baseTheme,
	Description:        "Share link email with customizable text, logos, and colors; the share link is always added by the system",
	CustomerSelectable: new(true),
	Example:            shareLinkAccessExample,
	UISchema:           shareLinkUISchema,
	Variables:          shareLinkVariables,
	SystemKeys:         payloadKeys[ShareLinkEmail](),
	Subject: func(_ RuntimeEmailConfig, req ShareLinkAccessRequest) string {
		return req.Subject
	},
	Build: func(cfg RuntimeEmailConfig, req ShareLinkAccessRequest) render.ContentBody {
		return shareLinkBody(customShareLinkConfig(cfg, req.BrandOverrides), req.ShareLinkEmail, req.MessageContent, req.BrandOverrides)
	},
	Config: func(cfg RuntimeEmailConfig, req ShareLinkAccessRequest) RuntimeEmailConfig {
		return customShareLinkConfig(cfg, req.BrandOverrides)
	},
})

var shareLinkCodeAccess = RegisterEmailOperation(Operation[ShareLinkCodeAccessRequest]{
	Op:                 ShareLinkCodeAccessOp,
	Theme:              baseTheme,
	Description:        "Share link verification code email with customizable text, logos, and colors; the code is always added by the system",
	CustomerSelectable: new(true),
	Example:            shareLinkCodeAccessExample,
	UISchema:           shareLinkCodeUISchema,
	Variables:          shareLinkVariables,
	SystemKeys:         payloadKeys[ShareLinkCodeEmail](),
	Subject: func(_ RuntimeEmailConfig, req ShareLinkCodeAccessRequest) string {
		return req.Subject
	},
	Build: func(cfg RuntimeEmailConfig, req ShareLinkCodeAccessRequest) render.ContentBody {
		return shareLinkCodeBody(customShareLinkConfig(cfg, req.BrandOverrides), req.ShareLinkCodeEmail, req.MessageContent)
	},
	Config: func(cfg RuntimeEmailConfig, req ShareLinkCodeAccessRequest) RuntimeEmailConfig {
		return customShareLinkConfig(cfg, req.BrandOverrides)
	},
})

// shareLinkBody builds the share link email body from the content, always linking the button to the share URL
func shareLinkBody(cfg RuntimeEmailConfig, req ShareLinkEmail, content MessageContent, brand BrandOverrides) render.ContentBody {
	return render.ContentBody{
		Preheader: content.Preheader,
		Header:    defaultHeader(cfg),
		Title:     content.Title,
		Intros:    render.IntrosBlock{Paragraphs: content.Intros},
		Actions: []render.Action{{
			Instructions: shareLinkForwardNotice,
			Button: render.Button{
				Text:      cmp.Or(content.ButtonText, shareLinkButtonText),
				Link:      req.URL,
				Color:     brand.ButtonColor,
				TextColor: brand.ButtonTextColor,
			},
		}},
	}
}

// shareLinkCodeBody builds the verification code email body from the content, always showing the code and how long it lasts
func shareLinkCodeBody(cfg RuntimeEmailConfig, req ShareLinkCodeEmail, content MessageContent) render.ContentBody {
	return render.ContentBody{
		Preheader: content.Preheader,
		Header:    defaultHeader(cfg),
		Title:     content.Title,
		Intros:    render.IntrosBlock{Paragraphs: content.Intros},
		Actions: []render.Action{{
			Instructions: "This code expires in " + strconv.Itoa(req.ExpiresInMinutes) + " minutes. If you did not request it, you can ignore this email.",
			InviteCode:   req.Code,
		}},
	}
}

// customShareLinkConfig clears the Openlane header logo so a custom template without one renders no header, then applies the authored brand overrides
func customShareLinkConfig(cfg RuntimeEmailConfig, brand BrandOverrides) RuntimeEmailConfig {
	cfg.HeaderLogoURL = ""

	return brand.apply(cfg)
}

// sendShareLink emails a share link through the organization's share link template, or the system email when it has none
func sendShareLink(ctx context.Context, req types.OperationRequest, client *Client, cfg SendShareLinkRequest) (json.RawMessage, error) {
	return nil, sendOrgTemplated(ctx, req, client, cfg.OwnerID, shareLinkEmail, shareLinkAccess, cfg.ShareLinkEmail)
}

// sendShareLinkCode emails a share link verification code through the organization's code template, or the system email when it has none
func sendShareLinkCode(ctx context.Context, req types.OperationRequest, client *Client, cfg SendShareLinkCodeRequest) (json.RawMessage, error) {
	return nil, sendOrgTemplated(ctx, req, client, cfg.OwnerID, shareLinkCodeEmail, shareLinkCodeAccess, cfg.ShareLinkCodeEmail)
}

// sendOrgTemplated sends a system email through the organization's most recently updated active template for its
// customer-selectable entry, and sends the system email unchanged when the organization has no such template
// the system keys are dropped from the template defaults so a template cannot change the recipient or the system-set fields
func sendOrgTemplated[S, C Recipient](ctx context.Context, req types.OperationRequest, client *Client, ownerID string, system Operation[S], custom Operation[C], input S) error {
	template, err := req.DB.EmailTemplate.Query().
		Where(
			emailtemplate.KeyEQ(custom.Name()),
			emailtemplate.ActiveEQ(true),
			emailtemplate.OwnerIDEQ(ownerID),
		).
		Order(emailtemplate.ByUpdatedAt(sql.OrderDesc())).
		First(auth.WithOrgInternalCaller(ctx, ownerID))
	if err != nil {
		if !generated.IsNotFound(err) {
			logx.FromContext(ctx).Warn().Err(err).Str("key", custom.Name()).Msg("failed loading organization email template, sending system email")
		}

		return system.dispatch(ctx, req, client, input)
	}

	payload, err := templatekit.BuildDispatchPayload(AuthoredDefaults(template.Defaults, custom.SystemKeys...), input)
	if err != nil {
		return err
	}

	return custom.SendByKey(ctx, req, client, payload)
}
