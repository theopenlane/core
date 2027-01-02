package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/theopenlane/echox/middleware/echocontext"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
	"gotest.tools/v3/poll"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	authmiddleware "github.com/theopenlane/core/v2/pkg/middleware/auth"
)

const (
	// accessRecordRequestPath is the test route of the request handler
	accessRecordRequestPath = "/trustcenter/access-record/request"
	// accessRecordDownloadPath is the test route of the download handler
	accessRecordDownloadPath = "/trustcenter/access-record"
)

// accessRecordToken signs an anonymous trust center credential
func (suite *HandlerTestSuite) accessRecordToken(t *testing.T, prefix, orgID, trustCenterID, email string, opts ...tokens.ConfigOpt) string {
	subject := prefix + ulids.New().String()

	token, _, err := suite.h.DBClient.TokenManager.CreateTokenPair(&tokens.Claims{
		Subject:       subject,
		UserID:        subject,
		OrgID:         orgID,
		Email:         email,
		TrustCenterID: trustCenterID,
	}, opts...)
	assert.NilError(t, err)

	return token
}

// recordAccessEvent stores an access event for the email address
func (suite *HandlerTestSuite) recordAccessEvent(t *testing.T, orgID, trustCenterID, email, path string, occurredAt time.Time) {
	ctx := auth.WithOrgInternalCaller(echocontext.NewTestEchoContext().Request().Context(), orgID)

	err := suite.db.AccessEvent.Create().
		SetOwnerID(orgID).
		SetEventID(ulids.New().String()).
		SetOccurredAt(occurredAt).
		SetAction(enums.AccessEventActionDownload).
		SetTrustCenterID(trustCenterID).
		SetResourcePath(path).
		SetSubjectEmail(email).
		Exec(ctx)
	assert.NilError(t, err)
}

func TestRequestAccessRecord(t *testing.T) {
	suite := suite.setupTest(t)

	suite.e.Add(http.MethodPost, accessRecordRequestPath, suite.h.RequestAccessRecord, suite.sharedAuthMiddleware, authmiddleware.BlockAnonymous(auth.CapTrustCenterAnonymous))

	ec := echocontext.NewTestEchoContext().Request().Context()
	internalCtx := auth.WithInternalOperationContext(suite.testUser1.UserCtx)

	mappableDomain, err := suite.db.MappableDomain.Create().
		SetName("record.openlane.io").
		SetZoneID("1234").
		Save(auth.WithCaller(ec, auth.NewSystemAdminCaller("", "", "")))
	assert.NilError(t, err)

	customDomain, err := suite.db.CustomDomain.Create().
		SetCnameRecord("trust.record.example").
		SetPurpose(enums.DomainPurposeTrustcenter).
		SetDomainType(enums.CustomDomainTypeExternal).
		SetMappableDomainID(mappableDomain.ID).
		SetOwnerID(suite.testUser1.OrganizationID).
		Save(suite.testUser1.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = suite.db.CustomDomain.DeleteOneID(customDomain.ID).Exec(internalCtx) })

	tc, err := suite.db.TrustCenter.Create().
		SetSlug("access-record-request").
		SetOwnerID(suite.testUser1.OrganizationID).
		SetCustomDomainID(customDomain.ID).
		Save(suite.testUser1.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = suite.db.TrustCenter.DeleteOneID(tc.ID).Exec(internalCtx) })

	other, err := suite.db.TrustCenter.Create().
		SetSlug("access-record-request").
		SetOwnerID(suite.testUser2.OrganizationID).
		Save(suite.testUser2.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() {
		_ = suite.db.TrustCenter.DeleteOneID(other.ID).Exec(auth.WithInternalOperationContext(suite.testUser2.UserCtx))
	})

	federalWithEvents := "requester@gsa.gov"
	commercialWithEvents := "requester@example.com"

	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, federalWithEvents, "/api/documents", time.Now())
	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, commercialWithEvents, "/api/documents", time.Now())

	visitor := suite.accessRecordToken(t, authmanager.AnonTrustCenterJWTPrefix, tc.OwnerID, tc.ID, "")
	otherVisitor := suite.accessRecordToken(t, authmanager.AnonTrustCenterJWTPrefix, other.OwnerID, other.ID, "")

	send := func(t *testing.T, token, email string) (int, string) {
		body, err := json.Marshal(models.AccessRecordRequest{Email: email})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodPost, accessRecordRequestPath, strings.NewReader(string(body)))
		req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

		if token != "" {
			req.Header.Set(httpsling.HeaderAuthorization, "Bearer "+token)
		}

		recorder := httptest.NewRecorder()

		suite.e.ServeHTTP(recorder, req)

		return recorder.Code, recorder.Body.String()
	}

	testCases := []struct {
		name          string
		token         string
		email         string
		expectedLinks int
	}{
		{
			name:          "federal address with access events is sent a link",
			token:         visitor,
			email:         "Requester@GSA.gov",
			expectedLinks: 1,
		},
		{
			name:  "federal address without access events is sent nothing",
			token: visitor,
			email: "nobody@gsa.gov",
		},
		{
			name:  "address outside the federal domains is sent nothing",
			token: visitor,
			email: commercialWithEvents,
		},
		{
			name:  "access events of another trust center do not qualify",
			token: otherVisitor,
			email: federalWithEvents,
		},
	}

	var replies []string

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			suite.ClearTestData()

			status, reply := send(t, tt.token, tt.email)
			assert.Check(t, is.Equal(http.StatusOK, status))

			replies = append(replies, reply)

			if tt.expectedLinks > 0 {
				poll.WaitOn(t, func(poll.LogT) poll.Result {
					suite.WaitForEvents()

					if len(suite.mockEmailSender().Messages()) < tt.expectedLinks {
						return poll.Continue("waiting for the access record link")
					}

					return poll.Success()
				})
			}

			suite.WaitForEvents()

			msgs := suite.mockEmailSender().Messages()
			assert.Assert(t, is.Len(msgs, tt.expectedLinks))

			for _, msg := range msgs {
				assert.Check(t, is.DeepEqual([]string{federalWithEvents}, msg.To))
				assert.Check(t, is.Contains(msg.HTML, "/access/events?token="))
				assert.Check(t, is.Contains(msg.Subject, "record of access"))
			}
		})
	}

	t.Run("every accepted request gets the same reply", func(t *testing.T) {
		assert.Assert(t, is.Len(replies, len(testCases)))

		for _, reply := range replies {
			assert.Check(t, is.Equal(replies[0], reply))
		}
	})

	t.Run("missing email is rejected", func(t *testing.T) {
		status, _ := send(t, visitor, "")
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
	})

	t.Run("request without a trust center credential is rejected", func(t *testing.T) {
		status, _ := send(t, "", federalWithEvents)
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})
}

func TestDownloadAccessRecord(t *testing.T) {
	suite := suite.setupTest(t)

	suite.e.Add(http.MethodGet, accessRecordDownloadPath, suite.h.DownloadAccessRecord, suite.sharedAuthMiddleware, authmiddleware.BlockAnonymous(auth.CapTrustCenterAnonymous))

	internalCtx := auth.WithInternalOperationContext(suite.testUser1.UserCtx)

	tc, err := suite.db.TrustCenter.Create().
		SetSlug("access-record-download").
		SetOwnerID(suite.testUser1.OrganizationID).
		Save(suite.testUser1.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = suite.db.TrustCenter.DeleteOneID(tc.ID).Exec(internalCtx) })

	other, err := suite.db.TrustCenter.Create().
		SetSlug("access-record-download").
		SetOwnerID(suite.testUser2.OrganizationID).
		Save(suite.testUser2.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() {
		_ = suite.db.TrustCenter.DeleteOneID(other.ID).Exec(auth.WithInternalOperationContext(suite.testUser2.UserCtx))
	})

	holder := "holder@gsa.gov"
	colleague := "colleague@gsa.gov"

	now := time.Now()

	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, holder, "/older", now.Add(-48*time.Hour))
	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, holder, "/newer", now.Add(-time.Hour))
	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, holder, "/outside-the-period", now.AddDate(-1, 0, 0))
	suite.recordAccessEvent(t, tc.OwnerID, tc.ID, colleague, "/colleague", now.Add(-time.Hour))
	suite.recordAccessEvent(t, other.OwnerID, other.ID, holder, "/other-trust-center", now.Add(-time.Hour))

	download := func(t *testing.T, token string) (int, models.AccessRecordReply) {
		req := httptest.NewRequest(http.MethodGet, accessRecordDownloadPath, nil)

		if token != "" {
			req.Header.Set(httpsling.HeaderAuthorization, "Bearer "+token)
		}

		recorder := httptest.NewRecorder()

		suite.e.ServeHTTP(recorder, req)

		var out models.AccessRecordReply

		if recorder.Code == http.StatusOK {
			assert.NilError(t, json.NewDecoder(recorder.Body).Decode(&out))
		}

		return recorder.Code, out
	}

	paths := func(record models.AccessRecordReply) []string {
		out := make([]string, 0, len(record.Events))

		for _, event := range record.Events {
			out = append(out, event.ResourcePath)
		}

		return out
	}

	t.Run("link returns the access events of its address and trust center, most recent first", func(t *testing.T) {
		status, record := download(t, suite.accessRecordToken(t, authmanager.AnonAccessRecordJWTPrefix, tc.OwnerID, tc.ID, holder))

		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, is.Equal(holder, record.Email))
		assert.Check(t, is.Equal(tc.ID, record.TrustCenterID))
		assert.Check(t, is.DeepEqual([]string{"/newer", "/older"}, paths(record)))
	})

	t.Run("link of another trust center returns only what that trust center served", func(t *testing.T) {
		status, record := download(t, suite.accessRecordToken(t, authmanager.AnonAccessRecordJWTPrefix, other.OwnerID, other.ID, holder))

		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, is.Equal(other.ID, record.TrustCenterID))
		assert.Check(t, is.DeepEqual([]string{"/other-trust-center"}, paths(record)))
	})

	t.Run("address without access events gets an empty record", func(t *testing.T) {
		status, record := download(t, suite.accessRecordToken(t, authmanager.AnonAccessRecordJWTPrefix, tc.OwnerID, tc.ID, "nobody@gsa.gov"))

		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, is.Len(record.Events, 0))
	})

	t.Run("browsing session is rejected", func(t *testing.T) {
		status, _ := download(t, suite.accessRecordToken(t, authmanager.AnonTrustCenterJWTPrefix, tc.OwnerID, tc.ID, ""))
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})

	t.Run("link sent for an access request is rejected", func(t *testing.T) {
		status, _ := download(t, suite.accessRecordToken(t, authmanager.AnonTrustCenterJWTPrefix, tc.OwnerID, tc.ID, holder))
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})

	t.Run("expired link is rejected", func(t *testing.T) {
		status, _ := download(t, suite.accessRecordToken(t, authmanager.AnonAccessRecordJWTPrefix, tc.OwnerID, tc.ID, holder, tokens.WithAccessDuration(-time.Minute)))
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})

	t.Run("tampered link is rejected", func(t *testing.T) {
		token := suite.accessRecordToken(t, authmanager.AnonAccessRecordJWTPrefix, tc.OwnerID, tc.ID, holder)

		status, _ := download(t, token[:len(token)-1])
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})

	t.Run("missing link is rejected", func(t *testing.T) {
		status, _ := download(t, "")
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
	})
}
