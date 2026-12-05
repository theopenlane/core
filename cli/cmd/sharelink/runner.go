//go:build cli

package sharelink

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/samber/lo"

	openlane "github.com/theopenlane/go-client"
	"github.com/theopenlane/go-client/graphclient"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/httpsling/httpclient"
)

const (
	// outcomePass marks a check that held
	outcomePass = "PASS"
	// outcomeFail marks a check that did not hold
	outcomeFail = "FAIL"
	// outcomeSkip marks a check that was not run
	outcomeSkip = "SKIP"

	// userAgent identifies the requests the scenarios send to the worker
	userAgent = "openlane-cli-sharelink-scenarios"
	// requestTimeout bounds a single request to the worker
	requestTimeout = 2 * time.Minute
	// tokenParam is the query parameter of the share URL carrying the share token
	tokenParam = "token"
	// downloadAction is the share page action that streams one file of the share
	downloadAction = "download"
	// fileIDField is the form field naming the file to download
	fileIDField = "file_id"
	// dispositionAttachment is the content disposition of a file sent as a download
	dispositionAttachment = "attachment"
	// dispositionInline is the content disposition of a file rendered in place
	dispositionInline = "inline"
	// noStoreCacheControl is the cache control every share response is sent with
	noStoreCacheControl = "private, no-store"
	// digestLength is the number of hex characters of a body digest shown in the results
	digestLength = 12
	// failureBodyLength is the most characters of a response body shown beside an unexpected status
	failureBodyLength = 120
)

// result is the outcome of one check of a scenario
type result struct {
	// Scenario is the scenario the check belongs to
	Scenario string `json:"scenario"`
	// Step is the behavior that was checked
	Step string `json:"step"`
	// Expected is the value the check required
	Expected string `json:"expected"`
	// Actual is the value that was observed
	Actual string `json:"actual"`
	// Outcome is PASS, FAIL, or SKIP
	Outcome string `json:"outcome"`
}

// link is a share link created by a scenario
type link struct {
	// Scenario is the scenario that created the share link
	Scenario string `json:"scenario"`
	// ID is the id of the share link
	ID string `json:"id"`
	// URL is the share URL carrying the share token
	URL string `json:"url"`
	// target is the parsed share URL
	target *url.URL
	// landing is whether the share URL opens the share page
	landing bool
}

// action returns the URL of one of the share page actions of the share link
func (l link) action(name string) string {
	return l.target.JoinPath(name).String()
}

// with returns the share URL with a query parameter set
func (l link) with(key, value string) string {
	target := *l.target
	query := target.Query()
	query.Set(key, value)
	target.RawQuery = query.Encode()

	return target.String()
}

// tokenless returns the share URL without its share token
func (l link) tokenless() string {
	target := *l.target
	target.RawQuery = ""

	return target.String()
}

// reply is the response of the worker to one request
type reply struct {
	// status is the response status code
	status int
	// header is the response headers
	header http.Header
	// cookies is the cookies the response set
	cookies []*http.Cookie
	// body is the full response body
	body []byte
}

// withForm sends the values as a form-encoded body, which is what the share page posts
func withForm(values url.Values) httpsling.Option {
	return httpsling.OptionFunc(func(req *httpsling.Requester) error {
		return req.Apply(httpsling.Form(), httpsling.Body(values))
	})
}

// withCredentials presents an openlane credential, which the worker forwards to the api
func withCredentials(credentials openlane.Authorization) httpsling.Option {
	return httpsling.Middleware(func(next httpsling.Doer) httpsling.Doer {
		return httpsling.DoerFunc(func(req *http.Request) (*http.Response, error) {
			credentials.SetAuthorizationHeader(req)
			credentials.SetSessionCookie(req)

			return next.Do(req)
		})
	})
}

// withCookie presents a cookie
func withCookie(cookie *http.Cookie) httpsling.Option {
	return httpsling.Middleware(func(next httpsling.Doer) httpsling.Doer {
		return httpsling.DoerFunc(func(req *http.Request) (*http.Response, error) {
			req.AddCookie(cookie)

			return next.Do(req)
		})
	})
}

// runner seeds the test files and share links of a run and collects the outcome of every check
type runner struct {
	// client is the authenticated api client the files and share links are created with
	client *openlane.Client
	// worker sends requests to the share URLs without following redirects
	worker *httpsling.Requester
	// creator is the credential the share links are created under
	creator openlane.Authorization
	// otherToken is a credential of a caller that did not create the share links
	otherToken string
	// recipient is the email address recipient-bound share links are addressed to
	recipient string
	// origin is the console origin allowed to read share responses cross-origin
	origin string
	// runID names the files and share links of the run
	runID string
	// files is the generated test files by kind
	files map[string]*fixture
	// evidenceID is the evidence the test files are attached to
	evidenceID string
	// scenario is the name of the scenario being run
	scenario string
	// results is the outcome of every check so far
	results []result
	// links is every share link created so far
	links []link
	// input reads the answers to prompts
	input *bufio.Reader
	// prompts is where prompts are written
	prompts io.Writer
}

// newWorker returns the requester used against the share URLs; redirects are returned instead of followed and
// responses are requested uncompressed so the content length the worker sends is observable
func newWorker() (*httpsling.Requester, error) {
	return httpsling.New(
		httpsling.Client(
			httpclient.NoRedirects(),
			httpclient.Timeout(requestTimeout),
			httpclient.TransportOption(func(transport *http.Transport) error {
				transport.DisableCompression = true
				transport.ForceAttemptHTTP2 = true

				return nil
			}),
		),
		httpsling.Header(httpsling.HeaderUserAgent, userAgent),
	)
}

// record adds the outcome of one check of the current scenario
func (r *runner) record(step, expected, actual, outcome string) {
	r.results = append(r.results, result{Scenario: r.scenario, Step: step, Expected: expected, Actual: actual, Outcome: outcome})
}

// check records whether the observed value is the expected one
func (r *runner) check(step, expected, actual string) {
	r.record(step, expected, actual, lo.Ternary(expected == actual, outcomePass, outcomeFail))
}

// contains records whether the text holds, or when want is false omits, the fragment
func (r *runner) contains(step, text, fragment string, want bool) {
	found := strings.Contains(text, fragment)
	describe := func(present bool) string {
		return lo.Ternary(present, "contains ", "omits ") + strconv.Quote(fragment)
	}

	r.record(step, describe(want), describe(found), lo.Ternary(found == want, outcomePass, outcomeFail))
}

// refused records whether the api turned a request down
func (r *runner) refused(step string, err error) {
	if err == nil {
		r.record(step, "refused", "accepted", outcomeFail)

		return
	}

	r.record(step, "refused", "refused: "+err.Error(), outcomePass)
}

// skip records a check that was not run and why
func (r *runner) skip(step, reason string) {
	r.record(step, "", reason, outcomeSkip)
}

// send performs one request against the worker and reads the whole response
func (r *runner) send(ctx context.Context, method, target string, opts ...httpsling.Option) (reply, error) {
	var body bytes.Buffer

	res, _, err := r.worker.ReceiveTo(ctx, &body, append([]httpsling.Option{httpsling.Method(method, target)}, opts...)...)
	if err != nil {
		return reply{}, err
	}

	return reply{status: res.StatusCode, header: res.Header, cookies: res.Cookies(), body: body.Bytes()}, nil
}

// request sends one request to the worker and records whether it answered with the wanted status; a request that
// could not be completed is recorded as a failure and yields an empty reply
func (r *runner) request(ctx context.Context, step, method, target string, want int, opts ...httpsling.Option) reply {
	return r.requestAny(ctx, step, method, target, []int{want}, opts...)
}

// requestAny is request for a check that more than one status satisfies, as when the edge answers before the worker
func (r *runner) requestAny(ctx context.Context, step, method, target string, wants []int, opts ...httpsling.Option) reply {
	expected := strings.Join(lo.Map(wants, func(want int, _ int) string { return strconv.Itoa(want) }), " or ")

	got, err := r.send(ctx, method, target, opts...)

	switch {
	case err != nil:
		r.record(step, expected, err.Error(), outcomeFail)
	case !lo.Contains(wants, got.status):
		r.record(step, expected, fmt.Sprintf("%d %s", got.status, lo.Substring(strings.Join(strings.Fields(string(got.body)), " "), 0, failureBodyLength)), outcomeFail)
	default:
		r.record(step, expected, strconv.Itoa(got.status), outcomePass)
	}

	return got
}

// download posts the share page download form for one file of the share link
func (r *runner) download(ctx context.Context, step string, l link, fileID string, want int, opts ...httpsling.Option) reply {
	return r.request(ctx, step, http.MethodPost, l.action(downloadAction), want, append(opts, withForm(url.Values{fileIDField: {fileID}}))...)
}

// page opens the share URL as a visitor would: it must redirect to the share page, which must render
func (r *runner) page(ctx context.Context, step string, l link, opts ...httpsling.Option) reply {
	redirect := r.request(ctx, step+" redirect", http.MethodGet, l.URL, http.StatusSeeOther, opts...)

	location, err := l.target.Parse(redirect.header.Get("Location"))
	if err != nil {
		r.record(step, strconv.Itoa(http.StatusOK), err.Error(), outcomeFail)

		return reply{}
	}

	return r.request(ctx, step, http.MethodGet, location.String(), http.StatusOK, opts...)
}

// served records whether a successful download carried the test file with the headers the worker sends for it
func (r *runner) served(step string, got reply, f *fixture, disposition string) {
	if got.status != http.StatusOK {
		return
	}

	r.check(step+" body", digest(f.content), digest(got.body))
	r.check(step+" content type", f.contentType, got.header.Get("Content-Type"))
	r.check(step+" content length", strconv.Itoa(len(f.content)), got.header.Get("Content-Length"))
	r.check(step+" content disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disposition, url.PathEscape(f.name)), got.header.Get("Content-Disposition"))
	r.check(step+" cache control", noStoreCacheControl, got.header.Get("Cache-Control"))
}

// digest returns a short sha256 digest of a body, enough to tell two bodies apart in the results
func digest(body []byte) string {
	sum := sha256.Sum256(body)

	return hex.EncodeToString(sum[:])[:digestLength]
}

// share creates a share link for the current scenario and records whether it opens the share page as expected
func (r *runner) share(ctx context.Context, input graphclient.CreateShareLinkInput, wantLanding bool) (link, error) {
	l, err := r.create(ctx, input)
	if err != nil {
		return link{}, err
	}

	r.check("landing page", strconv.FormatBool(wantLanding), strconv.FormatBool(l.landing))

	return l, nil
}

// create creates a share link named after the current scenario and keeps track of it
func (r *runner) create(ctx context.Context, input graphclient.CreateShareLinkInput) (link, error) {
	input.Name = new(r.scenario + " " + r.runID)

	created, err := r.client.CreateShareLink(ctx, input)
	if err != nil {
		return link{}, err
	}

	node := created.CreateShareLink.ShareLink

	l := link{Scenario: r.scenario, ID: node.ID, URL: lo.FromPtr(node.URL), landing: lo.FromPtr(node.LandingPage)}
	r.links = append(r.links, l)

	if l.URL == "" {
		return link{}, ErrShareURLMissing
	}

	l.target, err = url.Parse(l.URL)
	if err != nil {
		return link{}, err
	}

	return l, nil
}

// revoke revokes a share link
func (r *runner) revoke(ctx context.Context, l link) error {
	_, err := r.client.UpdateShareLink(ctx, l.ID, graphclient.UpdateShareLinkInput{RevokedAt: new(time.Now())})

	return err
}

// uses records whether the share link counted the wanted number of downloads, each with its access event
func (r *runner) uses(ctx context.Context, l link, want int64) {
	expected := strconv.FormatInt(want, 10)

	got, err := r.client.GetShareLinkByID(ctx, l.ID)
	if err != nil {
		r.record("use count", expected, err.Error(), outcomeFail)

		return
	}

	r.check("use count", expected, strconv.FormatInt(got.ShareLink.UseCount, 10))
	r.check("access events", expected, strconv.FormatInt(got.ShareLink.ShareLinkAccessEvents.TotalCount, 10))
}

// ask prompts for a line of input and returns it trimmed
func (r *runner) ask(prompt string) (string, error) {
	if _, err := fmt.Fprint(r.prompts, prompt); err != nil {
		return "", err
	}

	line, err := r.input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	return strings.TrimSpace(line), nil
}

// cleanup deletes the share links, files, and evidence the run created
func (r *runner) cleanup(ctx context.Context) {
	for _, l := range lo.UniqBy(r.links, func(l link) string { return l.ID }) {
		if _, err := r.client.DeleteShareLink(ctx, l.ID); err != nil {
			log.Warn().Err(err).Str("share_link_id", l.ID).Msg("unable to delete share link")
		}
	}

	for _, f := range r.files {
		if _, err := r.client.DeleteFile(ctx, f.id); err != nil {
			log.Warn().Err(err).Str("file_id", f.id).Msg("unable to delete test file")
		}
	}

	if _, err := r.client.DeleteEvidence(ctx, r.evidenceID); err != nil {
		log.Warn().Err(err).Str("evidence_id", r.evidenceID).Msg("unable to delete test evidence")
	}
}
