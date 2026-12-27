package graphapihistory

import (
	"net/http"
	"net/http/httptest"
	"testing"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/graphapi/common"
)

func TestRoutesBlockAnonymousCallers(t *testing.T) {
	e := echo.New()
	(&Handler{}).Routes(e.Group(""))

	testCases := []struct {
		name   string
		method string
		caller *auth.Caller
	}{
		{
			name:   "trust center caller cannot post",
			method: http.MethodPost,
			caller: auth.NewTrustCenterCaller("org1", "anon_tc_abc", "Anonymous User", ""),
		},
		{
			name:   "trust center caller cannot get",
			method: http.MethodGet,
			caller: auth.NewTrustCenterCaller("org1", "anon_tc_abc", "Anonymous User", ""),
		},
		{
			name:   "questionnaire caller cannot post",
			method: http.MethodPost,
			caller: auth.NewQuestionnaireCaller("org1", "anon_questionnaire_abc", "Anonymous User", ""),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/history/"+common.GraphPath, nil)
			req = req.WithContext(auth.WithCaller(req.Context(), tc.caller))
			rec := httptest.NewRecorder()

			e.ServeHTTP(rec, req)

			assert.Check(t, is.Equal(http.StatusUnauthorized, rec.Code))
		})
	}
}
