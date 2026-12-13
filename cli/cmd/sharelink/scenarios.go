//go:build cli

package sharelink

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/samber/lo"

	openlane "github.com/theopenlane/go-client"
	"github.com/theopenlane/go-client/graphclient"
	"github.com/theopenlane/httpsling"
)

const (
	// shortLifetime is how long the share link of the expiry scenario lives
	shortLifetime = 30 * time.Second
	// expiryGrace is how long past the expiry the scenario waits before expecting the share link to be gone
	expiryGrace = 3 * time.Second
	// overlongLifetime is a lifetime beyond the thirty days a share link may be created with
	overlongLifetime = 31 * 24 * time.Hour
	// cappedUses is the download cap of the max uses scenario
	cappedUses = 2
	// twoUses is the use count of a share link after two downloads
	twoUses = 2
	// rangeLength is the number of bytes asked for by the ranged download
	rangeLength = 1024
	// unknownFileID is a well-formed id that names no file
	unknownFileID = "01J00000000000000000000000"
	// nonRecipientEmail is an address no share link is addressed to
	nonRecipientEmail = "not-the-recipient@example.com"
	// unlistedOrigin is an origin the worker does not allow cross-origin reads from
	unlistedOrigin = "https://unlisted.example.com"
	// placeholderCode is a verification code presented when the real one is not expected to be accepted
	placeholderCode = "000000"
	// alternateCode stands in for the placeholder when the placeholder is the real code
	alternateCode = "111111"
	// verifiedCookiePrefix starts the name of the cookie holding the verified-recipient token of a share
	verifiedCookiePrefix = "share_verified_"
	// codeAction is the share page action that emails a verification code
	codeAction = "code"
	// verifyAction is the share page action that exchanges a verification code for the verified cookie
	verifyAction = "verify"
	// emailField is the form field naming the recipient
	emailField = "email"
	// codeField is the form field carrying the verification code
	codeField = "code"

	// referrerMeta is the tag the share page keeps its URL out of referrers with
	referrerMeta = `<meta name="referrer" content="no-referrer"`

	// revokedMessage is what the worker tells a visitor of a revoked share link
	revokedMessage = "This share link has been revoked."
	// expiredMessage is what the worker tells a visitor of an expired share link
	expiredMessage = "This share link has expired."
	// exhaustedMessage is what the worker tells a visitor of a share link with no downloads left
	exhaustedMessage = "This share link has reached its download limit."
)

// scenario is one share link configuration and the behavior checked against it
type scenario struct {
	// name selects the scenario and labels its share links and results
	name string
	// run seeds the scenario and records its checks; an error stops the scenario
	run func(ctx context.Context, r *runner) error
}

// scenarios is every scenario in the order it is run
var scenarios = []scenario{
	{name: "validation", run: validationScenario},
	{name: "direct", run: directScenario},
	{name: "direct-inline", run: directInlineScenario},
	{name: "direct-range", run: directRangeScenario},
	{name: "landing", run: landingScenario},
	{name: "multi-file", run: multiFileScenario},
	{name: "max-uses", run: maxUsesScenario},
	{name: "revoked-direct", run: revokedDirectScenario},
	{name: "revoked-landing", run: revokedLandingScenario},
	{name: "session-direct", run: sessionDirectScenario},
	{name: "session-landing", run: sessionLandingScenario},
	{name: "cors", run: corsScenario},
	{name: "recipient", run: recipientScenario},
	{name: "expired", run: expiredScenario},
}

// validationScenario checks the inputs the api refuses when a share link is created or updated
func validationScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]
	now := time.Now()

	refusals := []struct {
		step  string
		input graphclient.CreateShareLinkInput
	}{
		{step: "expiry in the past", input: graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, ExpiresAt: new(now.Add(-time.Hour))}},
		{step: "expiry beyond thirty days", input: graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, ExpiresAt: new(now.Add(overlongLifetime))}},
		{step: "negative max uses", input: graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, MaxUses: new(int64(-1))}},
		{step: "malformed recipient", input: graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, RecipientEmails: []string{"not-an-email"}}},
		{step: "no files", input: graphclient.CreateShareLinkInput{FileIDs: []string{}}},
		{step: "unknown file", input: graphclient.CreateShareLinkInput{FileIDs: []string{unknownFileID}}},
	}

	for _, refusal := range refusals {
		_, err := r.create(ctx, refusal.input)
		r.refused(refusal.step, err)
	}

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}}, false)
	if err != nil {
		return err
	}

	_, err = r.client.UpdateShareLink(ctx, l.ID, graphclient.UpdateShareLinkInput{MaxUses: new(int64(cappedUses))})
	r.refused("download cap on a direct link", err)

	if err := r.revoke(ctx, l); err != nil {
		return err
	}

	_, err = r.client.UpdateShareLink(ctx, l.ID, graphclient.UpdateShareLinkInput{ClearRevokedAt: new(true)})
	r.refused("undo a revocation", err)

	return nil
}

// directScenario checks a single file share link with no options, which streams the file from the share URL
func directScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}}, false)
	if err != nil {
		return err
	}

	tampered := l.with(tokenParam, l.target.Query().Get(tokenParam)+"x")

	r.served("download", r.request(ctx, "download", http.MethodGet, l.URL, http.StatusOK), file, dispositionAttachment)
	// the edge blocks a tokenless request before it reaches the worker
	r.requestAny(ctx, "missing token", http.MethodGet, l.tokenless(), []int{http.StatusBadRequest, http.StatusForbidden})
	r.request(ctx, "tampered token", http.MethodGet, tampered, http.StatusForbidden)
	r.request(ctx, "tampered token as a browser navigation", http.MethodGet, tampered, http.StatusSeeOther, httpsling.Header("Accept", "text/html"))
	r.request(ctx, "head never downloads", http.MethodHead, l.URL, http.StatusMethodNotAllowed)
	// the edge refuses a prefetch before it reaches the worker
	r.requestAny(ctx, "prefetch never downloads", http.MethodGet, l.URL, []int{http.StatusBadRequest, http.StatusServiceUnavailable}, httpsling.Header("Sec-Purpose", "prefetch"))
	r.download(ctx, "share page download on a direct link", l, file.id, http.StatusSeeOther)

	r.uses(ctx, l, 1)

	return nil
}

// directInlineScenario checks that a direct link renders in place only when asked to and only for a renderable type
func directInlineScenario(ctx context.Context, r *runner) error {
	picture := r.files[imageFixture]
	text := r.files[textFixture]

	pictureLink, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{picture.id}}, false)
	if err != nil {
		return err
	}

	inline := pictureLink.with("disposition", dispositionInline)

	// listed beside the share URL so the link that renders in a browser can be opened as printed
	r.links = append(r.links, link{Scenario: r.scenario + " (image, renders in browser)", ID: pictureLink.ID, URL: inline})

	r.served("inline image", r.request(ctx, "inline image", http.MethodGet, inline, http.StatusOK), picture, dispositionInline)
	r.served("image by default", r.request(ctx, "image by default", http.MethodGet, pictureLink.URL, http.StatusOK), picture, dispositionAttachment)

	r.uses(ctx, pictureLink, twoUses)

	document := r.files[pdfFixture]

	documentLink, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{document.id}}, false)
	if err != nil {
		return err
	}

	inline = documentLink.with("disposition", dispositionInline)

	r.links = append(r.links, link{Scenario: r.scenario + " (pdf, renders in browser)", ID: documentLink.ID, URL: inline})

	r.served("inline pdf", r.request(ctx, "inline pdf", http.MethodGet, inline, http.StatusOK), document, dispositionInline)

	r.uses(ctx, documentLink, 1)

	textLink, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{text.id}}, false)
	if err != nil {
		return err
	}

	inline = textLink.with("disposition", dispositionInline)

	r.served("inline text stays a download", r.request(ctx, "inline text stays a download", http.MethodGet, inline, http.StatusOK), text, dispositionAttachment)

	r.uses(ctx, textLink, 1)

	return nil
}

// directRangeScenario checks ranged and whole downloads of a multi megabyte file through a direct link
func directRangeScenario(ctx context.Context, r *runner) error {
	file := r.files[largeFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}}, false)
	if err != nil {
		return err
	}

	part := r.request(ctx, "ranged download", http.MethodGet, l.URL, http.StatusPartialContent, httpsling.Header("Range", fmt.Sprintf("bytes=0-%d", rangeLength-1)))
	r.check("ranged download content range", fmt.Sprintf("bytes 0-%d/%d", rangeLength-1, len(file.content)), part.header.Get("Content-Range"))
	r.check("ranged download body", digest(file.content[:rangeLength]), digest(part.body))

	r.served("whole download", r.request(ctx, "whole download", http.MethodGet, l.URL, http.StatusOK), file, dispositionAttachment)

	r.uses(ctx, l, twoUses)

	return nil
}

// landingScenario checks a single file share link that asks for the share page
func landingScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, LandingPage: new(true)}, true)
	if err != nil {
		return err
	}

	page := r.page(ctx, "share page", l)
	r.contains("share page lists the file", string(page.body), file.name, true)
	// the edge rewrites the header, so the policy the page sets for itself is what holds
	r.contains("share page referrer policy", string(page.body), referrerMeta, true)
	r.check("share page robots tag", "noindex", page.header.Get("X-Robots-Tag"))
	r.contains("share page content security policy", page.header.Get("Content-Security-Policy"), "default-src 'self'", true)

	r.request(ctx, "head redirects to the share page", http.MethodHead, l.URL, http.StatusSeeOther)
	r.served("download", r.download(ctx, "download", l, file.id, http.StatusOK), file, dispositionAttachment)
	r.download(ctx, "file outside the share", l, r.files[imageFixture].id, http.StatusSeeOther)

	// only the download counts, opening the page does not
	r.uses(ctx, l, 1)

	return nil
}

// multiFileScenario checks that a share link of several files always opens the share page and serves each file
func multiFileScenario(ctx context.Context, r *runner) error {
	shared := []*fixture{r.files[textFixture], r.files[imageFixture]}

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: lo.Map(shared, func(f *fixture, _ int) string { return f.id })}, true)
	if err != nil {
		return err
	}

	page := r.page(ctx, "share page", l)

	for _, file := range shared {
		r.contains("share page lists "+file.name, string(page.body), file.name, true)
		r.served("download "+file.name, r.download(ctx, "download "+file.name, l, file.id, http.StatusOK), file, dispositionAttachment)
	}

	r.uses(ctx, l, int64(len(shared)))

	return nil
}

// maxUsesScenario checks that a capped share link opens the share page and stops serving once the cap is reached
func maxUsesScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, MaxUses: new(int64(cappedUses))}, true)
	if err != nil {
		return err
	}

	r.page(ctx, "share page", l)

	for attempt := range cappedUses {
		step := "download " + strconv.Itoa(attempt+1)
		r.served(step, r.download(ctx, step, l, file.id, http.StatusOK), file, dispositionAttachment)
	}

	r.download(ctx, "download past the cap", l, file.id, http.StatusSeeOther)

	page := r.page(ctx, "exhausted share page", l)
	r.contains("exhausted share page message", string(page.body), exhaustedMessage, true)

	r.uses(ctx, l, cappedUses)

	return nil
}

// revokedDirectScenario checks that a direct link stops serving once it is revoked
func revokedDirectScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}}, false)
	if err != nil {
		return err
	}

	r.served("download before revocation", r.request(ctx, "download before revocation", http.MethodGet, l.URL, http.StatusOK), file, dispositionAttachment)

	if err := r.revoke(ctx, l); err != nil {
		return err
	}

	gone := r.request(ctx, "download after revocation", http.MethodGet, l.URL, http.StatusGone)
	r.contains("revoked message", string(gone.body), revokedMessage, true)

	r.uses(ctx, l, 1)

	return nil
}

// revokedLandingScenario checks that a share page link explains the revocation and stops serving once it is revoked
func revokedLandingScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, LandingPage: new(true)}, true)
	if err != nil {
		return err
	}

	r.served("download before revocation", r.download(ctx, "download before revocation", l, file.id, http.StatusOK), file, dispositionAttachment)

	if err := r.revoke(ctx, l); err != nil {
		return err
	}

	page := r.page(ctx, "revoked share page", l)
	r.contains("revoked share page message", string(page.body), revokedMessage, true)
	r.download(ctx, "download after revocation", l, file.id, http.StatusSeeOther)

	r.uses(ctx, l, 1)

	return nil
}

// sessionDirectScenario checks that a session-bound direct link serves only the caller that created it
func sessionDirectScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, RequireSession: new(true)}, false)
	if err != nil {
		return err
	}

	r.request(ctx, "no credential", http.MethodGet, l.URL, http.StatusUnauthorized)
	r.served("creator credential", r.request(ctx, "creator credential", http.MethodGet, l.URL, http.StatusOK, withCredentials(r.creator)), file, dispositionAttachment)

	if r.otherToken == "" {
		r.skip("another caller", "no --other-token given")
	} else {
		r.request(ctx, "another caller", http.MethodGet, l.URL, http.StatusForbidden, withCredentials(openlane.Authorization{BearerToken: r.otherToken}))
	}

	r.uses(ctx, l, 1)

	return nil
}

// sessionLandingScenario checks that a session-bound share page link serves only the caller that created it
func sessionLandingScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, RequireSession: new(true), LandingPage: new(true)}, true)
	if err != nil {
		return err
	}

	denied := r.download(ctx, "no credential", l, file.id, http.StatusSeeOther)
	r.contains("no credential reason", denied.header.Get("Location"), "downloadError=session_required", true)

	r.served("creator credential", r.download(ctx, "creator credential", l, file.id, http.StatusOK, withCredentials(r.creator)), file, dispositionAttachment)

	if r.otherToken == "" {
		r.skip("another caller", "no --other-token given")
	} else {
		denied = r.download(ctx, "another caller", l, file.id, http.StatusSeeOther, withCredentials(openlane.Authorization{BearerToken: r.otherToken}))
		r.contains("another caller reason", denied.header.Get("Location"), "downloadError=forbidden", true)
	}

	r.uses(ctx, l, 1)

	return nil
}

// corsScenario checks that only the console origin may read a direct link cross-origin
func corsScenario(ctx context.Context, r *runner) error {
	if r.origin == "" {
		r.skip("cross-origin download", "no --origin given")

		return nil
	}

	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}}, false)
	if err != nil {
		return err
	}

	preflight := r.request(ctx, "preflight", http.MethodOptions, l.URL, http.StatusNoContent, httpsling.Header("Origin", r.origin), httpsling.Header("Access-Control-Request-Method", http.MethodGet))
	r.check("preflight allowed origin", r.origin, preflight.header.Get("Access-Control-Allow-Origin"))

	allowed := r.request(ctx, "console origin download", http.MethodGet, l.URL, http.StatusOK, httpsling.Header("Origin", r.origin))
	r.check("console origin allowed", r.origin, allowed.header.Get("Access-Control-Allow-Origin"))
	r.check("console origin credentials", "true", allowed.header.Get("Access-Control-Allow-Credentials"))

	unlisted := r.request(ctx, "unlisted origin download", http.MethodGet, l.URL, http.StatusOK, httpsling.Header("Origin", unlistedOrigin))
	r.check("unlisted origin not allowed", "", unlisted.header.Get("Access-Control-Allow-Origin"))

	// the preflight never downloads
	r.uses(ctx, l, twoUses)

	return nil
}

// recipientScenario checks a recipient-bound share link: nothing is listed or served until the recipient verifies
// the code emailed to them, which is read from the prompt
func recipientScenario(ctx context.Context, r *runner) error {
	if r.recipient == "" {
		r.skip("recipient verification", "no --recipient given")

		return nil
	}

	file := r.files[textFixture]

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, RecipientEmails: []string{r.recipient}}, true)
	if err != nil {
		return err
	}

	verify := func(step, code string, want int) reply {
		return r.request(ctx, step, http.MethodPost, l.action(verifyAction), want, withForm(url.Values{emailField: {r.recipient}, codeField: {code}}))
	}

	page := r.page(ctx, "share page before verification", l)
	r.contains("file hidden before verification", string(page.body), file.name, false)
	r.download(ctx, "download before verification", l, file.id, http.StatusSeeOther)
	verify("verify before a code is issued", placeholderCode, http.StatusForbidden)

	// the answer is the same whether or not the address is the recipient
	r.request(ctx, "code request for another address", http.MethodPost, l.action(codeAction), http.StatusNoContent, withForm(url.Values{emailField: {nonRecipientEmail}}))
	r.request(ctx, "code request for the recipient", http.MethodPost, l.action(codeAction), http.StatusNoContent, withForm(url.Values{emailField: {r.recipient}}))

	code, err := r.ask(fmt.Sprintf("verification code emailed to %s (leave empty to skip): ", r.recipient))
	if err != nil {
		return err
	}

	if code == "" {
		r.skip("recipient verification", "no code entered")

		return nil
	}

	verify("wrong code", lo.Ternary(code == placeholderCode, alternateCode, placeholderCode), http.StatusForbidden)

	verified := verify("emailed code", code, http.StatusNoContent)

	cookie, found := lo.Find(verified.cookies, func(c *http.Cookie) bool { return c.Name == verifiedCookiePrefix+l.ID })
	r.check("verified cookie set", strconv.FormatBool(true), strconv.FormatBool(found))

	if !found {
		return nil
	}

	page = r.page(ctx, "share page after verification", l, withCookie(cookie))
	r.contains("file listed after verification", string(page.body), file.name, true)

	r.served("download after verification", r.download(ctx, "download after verification", l, file.id, http.StatusOK, withCookie(cookie)), file, dispositionAttachment)
	r.download(ctx, "download without the verified cookie", l, file.id, http.StatusSeeOther)

	r.uses(ctx, l, 1)

	return nil
}

// expiredScenario checks that a direct link serves until its expiry and is gone after it
func expiredScenario(ctx context.Context, r *runner) error {
	file := r.files[textFixture]
	expiresAt := time.Now().Add(shortLifetime)

	l, err := r.share(ctx, graphclient.CreateShareLinkInput{FileIDs: []string{file.id}, ExpiresAt: &expiresAt}, false)
	if err != nil {
		return err
	}

	r.served("download before expiry", r.request(ctx, "download before expiry", http.MethodGet, l.URL, http.StatusOK), file, dispositionAttachment)

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(expiresAt) + expiryGrace):
	}

	gone := r.request(ctx, "download after expiry", http.MethodGet, l.URL, http.StatusGone)
	r.contains("expired message", string(gone.body), expiredMessage, true)

	r.uses(ctx, l, 1)

	return nil
}
