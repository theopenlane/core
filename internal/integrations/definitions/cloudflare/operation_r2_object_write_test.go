package cloudflare

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	cf "github.com/cloudflare/cloudflare-go/v7"
	"github.com/cloudflare/cloudflare-go/v7/option"
	"gotest.tools/v3/assert"
	"gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/utils/jsonx"
)

func TestR2ObjectWrite(t *testing.T) {
	const (
		accountID = "account"
		bucket    = "bucket"
		key       = "allowlist.json"
		document  = `{"slugs":["acme"],"hosts":[]}`
	)

	config, err := jsonx.ToRawMessage(R2ObjectWrite{Bucket: bucket, Key: key, Content: json.RawMessage(document)})
	assert.NilError(t, err)

	assert.NilError(t, jsonx.Validate(R2ObjectWriteOp.Schema(), config))

	tests := []struct {
		name    string
		status  int
		wantErr error
	}{
		{name: "uploaded", status: http.StatusOK},
		{name: "upload rejected", status: http.StatusForbidden, wantErr: ErrR2ObjectUploadFailed},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var (
				method, path string
				body         []byte
			)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				method, path = req.Method, req.URL.Path
				body, _ = io.ReadAll(req.Body)

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"success":true,"errors":[],"messages":[],"result":{"key":"allowlist.json","etag":"etag"}}`))
			}))
			t.Cleanup(server.Close)

			client := &Client{
				Client: cf.NewClient(option.WithAPIToken("token"), option.WithBaseURL(server.URL), option.WithMaxRetries(0)),
				Config: ClientConfig{AccountID: accountID},
			}

			_, err := R2ObjectWriteOp.Handles(runR2ObjectWrite).Registration().Handle(t.Context(), types.OperationRequest{Client: client, Config: config})
			assert.Check(t, cmp.ErrorIs(err, tc.wantErr))
			assert.Check(t, cmp.Equal(http.MethodPut, method))
			assert.Check(t, cmp.Equal("/accounts/"+accountID+"/r2/buckets/"+bucket+"/objects/"+key, path))
			assert.Check(t, cmp.Equal(document, string(body)))
		})
	}
}
