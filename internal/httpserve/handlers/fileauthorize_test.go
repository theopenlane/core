package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"testing"

	"github.com/samber/lo"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/common/storagetypes"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
)

// registerFileAuthorizeRoute registers the file authorize endpoint behind the session middleware its route uses
func (suite *HandlerTestSuite) registerFileAuthorizeRoute() {
	suite.h.ForwarderSecret = shareTestSecret
	suite.setForwardedAuthOptions()

	suite.e.Add(http.MethodPost, "share/:id/authorize", suite.h.FileAuthorizeHandler, suite.h.RequireSessionOrBearer())
}

// sessionCookies creates a session for the user and returns the cookies a browser would hold for it
func (suite *HandlerTestSuite) sessionCookies(userID string) []*http.Cookie {
	recorder := httptest.NewRecorder()

	_, err := suite.h.SessionConfig.CreateAndStoreSession(context.Background(), recorder, userID)
	assert.NilError(suite.T(), err)

	return recorder.Result().Cookies()
}

// fileAccessToken mints the token a file URL issued to the user carries for the file
func (suite *HandlerTestSuite) fileAccessToken(userID string, f *ent.File) string {
	token, err := proxy.NewFileAccessToken(suite.h.TokenManager, proxy.FileAccess{
		FileID:      f.ID,
		SubjectID:   userID,
		ObjectKey:   f.StoragePath,
		ContentType: f.DetectedContentType,
		FileName:    f.ProvidedFileName,
	})
	assert.NilError(suite.T(), err)

	return token
}

// authorizeFile posts an authorize request for the file presenting the token, the forwarder secret, cookies, and bearer
func (suite *HandlerTestSuite) authorizeFile(fileID, token, secret string, cookies []*http.Cookie, bearer string) *httptest.ResponseRecorder {
	raw, err := json.Marshal(models.FileAuthorizeRequest{Token: token})
	assert.NilError(suite.T(), err)

	req := httptest.NewRequest(http.MethodPost, "/share/"+fileID+"/authorize", strings.NewReader(string(raw)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	if secret != "" {
		req.Header.Set(ratelimit.ForwarderSecretHeader, secret)
	}

	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}

	if bearer != "" {
		req.Header.Set(httpsling.HeaderAuthorization, "Bearer "+bearer)
	}

	recorder := httptest.NewRecorder()

	suite.e.ServeHTTP(recorder, req)

	return recorder
}

func TestFileAuthorizeHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)
	suite.registerFileAuthorizeRoute()

	fx := suite.seedShareFixture()
	stranger := suite.userBuilder(context.Background())

	served, other := fx.files[0], fx.files[1]

	ownerCookies := suite.sessionCookies(fx.userID)
	strangerCookies := suite.sessionCookies(stranger.ID)

	ownerBearer := suite.sessionToken(fx.userID, fx.orgID)
	strangerBearer := suite.sessionToken(stranger.ID, stranger.PersonalOrgID)

	ownerToken := suite.fileAccessToken(fx.userID, served)

	testCases := []struct {
		name           string
		fileID         string
		token          string
		secret         string
		cookies        []*http.Cookie
		bearer         string
		expectedStatus int
	}{
		{name: "session of the caller the url was issued to", fileID: served.ID, token: ownerToken, secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusOK},
		{name: "bearer of the caller the url was issued to", fileID: served.ID, token: ownerToken, secret: shareTestSecret, bearer: ownerBearer, expectedStatus: http.StatusOK},
		{name: "bearer of another user", fileID: served.ID, token: ownerToken, secret: shareTestSecret, bearer: strangerBearer, expectedStatus: http.StatusForbidden},
		{name: "bearer of another user with the session of the caller", fileID: served.ID, token: ownerToken, secret: shareTestSecret, cookies: ownerCookies, bearer: strangerBearer, expectedStatus: http.StatusForbidden},
		{name: "bearer that does not verify", fileID: served.ID, token: ownerToken, secret: shareTestSecret, bearer: shareTestWrongToken, expectedStatus: http.StatusUnauthorized},
		{name: "no session", fileID: served.ID, token: ownerToken, secret: shareTestSecret, expectedStatus: http.StatusUnauthorized},
		{name: "session of another user", fileID: served.ID, token: ownerToken, secret: shareTestSecret, cookies: strangerCookies, expectedStatus: http.StatusForbidden},
		{name: "token issued for another file", fileID: other.ID, token: ownerToken, secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusForbidden},
		{name: "token that does not verify", fileID: served.ID, token: shareTestWrongToken, secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusForbidden},
		{name: "share verified token", fileID: served.ID, token: suite.verifiedToken(served.ID, shareTestRecipient), secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusForbidden},
		{name: "session access token", fileID: served.ID, token: suite.sessionToken(fx.userID, fx.orgID), secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusForbidden},
		{name: "missing token", fileID: served.ID, secret: shareTestSecret, cookies: ownerCookies, expectedStatus: http.StatusBadRequest},
		{name: "wrong forwarder secret", fileID: served.ID, token: ownerToken, secret: "not-the-secret", cookies: ownerCookies, expectedStatus: http.StatusForbidden},
		{name: "missing forwarder secret", fileID: served.ID, token: ownerToken, cookies: ownerCookies, expectedStatus: http.StatusForbidden},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := suite.authorizeFile(tc.fileID, tc.token, tc.secret, tc.cookies, tc.bearer)
			assert.Assert(t, is.Equal(tc.expectedStatus, recorder.Code), recorder.Body.String())

			if tc.expectedStatus != http.StatusOK {
				return
			}

			var out models.FileAuthorizeResponse
			assert.NilError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
			assert.Check(t, is.Equal(served.StoragePath, out.Key))
			assert.Check(t, is.Equal(served.DetectedContentType, out.ContentType))
			assert.Check(t, is.Equal(served.ProvidedFileName, out.FileName))
		})
	}

	t.Run("session cookie is refreshed on the response", func(t *testing.T) {
		recorder := suite.authorizeFile(served.ID, ownerToken, shareTestSecret, ownerCookies, "")
		assert.Assert(t, is.Equal(http.StatusOK, recorder.Code), recorder.Body.String())

		names := lo.Map(recorder.Result().Cookies(), func(cookie *http.Cookie, _ int) string { return cookie.Name })

		assert.Check(t, is.Contains(names, suite.h.SessionConfig.CookieConfig.Name))
	})

	t.Run("disabled without configured secret", func(t *testing.T) {
		suite.h.ForwarderSecret = ""

		recorder := suite.authorizeFile(served.ID, ownerToken, shareTestSecret, ownerCookies, "")
		assert.Check(t, is.Equal(http.StatusNotFound, recorder.Code))
	})
}

// grantFileView lets the members of the organization view the file, as an upload does
func (suite *HandlerTestSuite) grantFileView(ctx context.Context, orgID, fileID string) {
	tuple := fgax.GetTupleKey(fgax.TupleRequest{
		SubjectID:       orgID,
		SubjectType:     "organization",
		SubjectRelation: fgax.MemberRelation,
		ObjectID:        fileID,
		ObjectType:      "file",
		Relation:        fgax.CanView,
	})

	_, err := suite.db.Authz.WriteTupleKeys(ctx, []fgax.TupleKey{tuple}, nil)
	assert.NilError(suite.T(), err)
}

func TestFileDownloadURLAuthorize(t *testing.T) {
	suite := suite.setupParallelTest(t).withAPIClient()
	suite.registerFileAuthorizeRoute()

	fx := suite.seedShareFixture()
	stranger := suite.userBuilder(context.Background())

	served := fx.files[0]
	suite.grantFileView(fx.ctx, fx.orgID, served.ID)

	userCtx := auth.NewTestContextWithOrgID(fx.userID, fx.orgID)

	resp, err := suite.api.TestGraphClient.GetFileDownloadURL(userCtx, served.ID)
	assert.NilError(t, err)

	downloadURL := lo.FromPtr(resp.File.DownloadURL)
	assert.Assert(t, strings.HasPrefix(downloadURL, shareTestBaseURL+"/"), downloadURL)

	// the storage worker takes the file id from the path and the token from the query
	target, err := url.Parse(downloadURL)
	assert.NilError(t, err)

	fileID, token := path.Base(target.Path), target.Query().Get("token")
	assert.Check(t, is.Equal(served.ID, fileID))
	assert.Assert(t, token != "")

	t.Run("session of the caller the url was issued to", func(t *testing.T) {
		recorder := suite.authorizeFile(fileID, token, shareTestSecret, suite.sessionCookies(fx.userID), "")
		assert.Assert(t, is.Equal(http.StatusOK, recorder.Code), recorder.Body.String())

		var out models.FileAuthorizeResponse
		assert.NilError(t, json.Unmarshal(recorder.Body.Bytes(), &out))
		assert.Check(t, is.Equal(served.StoragePath, out.Key))
		assert.Check(t, is.Equal(served.DetectedContentType, out.ContentType))
		assert.Check(t, is.Equal(served.ProvidedFileName, out.FileName))
	})

	t.Run("no session", func(t *testing.T) {
		recorder := suite.authorizeFile(fileID, token, shareTestSecret, nil, "")
		assert.Check(t, is.Equal(http.StatusUnauthorized, recorder.Code), recorder.Body.String())
	})

	t.Run("session of another user", func(t *testing.T) {
		recorder := suite.authorizeFile(fileID, token, shareTestSecret, suite.sessionCookies(stranger.ID), "")
		assert.Check(t, is.Equal(http.StatusForbidden, recorder.Code), recorder.Body.String())
	})

	t.Run("file with no stored object has no url", func(t *testing.T) {
		unstored, err := suite.db.File.Create().
			AddOrganizationIDs(fx.orgID).
			SetProvidedFileName("pending.pdf").
			SetProvidedFileExtension("pdf").
			SetDetectedContentType("application/pdf").
			SetStorageProvider(string(storagetypes.R2Provider)).
			Save(fx.ctx)
		assert.NilError(t, err)

		suite.grantFileView(fx.ctx, fx.orgID, unstored.ID)

		resp, err := suite.api.TestGraphClient.GetFileDownloadURL(userCtx, unstored.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("", lo.FromPtr(resp.File.DownloadURL)))
	})
}
