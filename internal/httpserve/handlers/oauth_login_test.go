package handlers

import (
	"testing"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestParseName(t *testing.T) {
	tests := []struct {
		name string
		user string
		want ent.CreateUserInput
	}{
		{
			name: "happy path",
			user: "Matty Anderson",
			want: ent.CreateUserInput{
				FirstName: new("Matty"),
				LastName:  new("Anderson"),
			},
		},
		{
			name: "very long name",
			user: "Matty Anderson Is The Best",
			want: ent.CreateUserInput{
				FirstName: new("Matty"),
				LastName:  new("Anderson Is The Best"),
			},
		},
		{
			name: "single name",
			user: "Matty",
			want: ent.CreateUserInput{
				FirstName: new("Matty"),
			},
		},
		{
			name: "empty name",
			user: "",
			want: ent.CreateUserInput{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseName(tt.user)

			assert.Check(t, is.DeepEqual(tt.want, got))
		})
	}
}

func TestValidateRedirectURI(t *testing.T) {
	h := &Handler{OauthProvider: OauthProviderConfig{RedirectURL: "https://console.example.com/login/sso"}}

	tests := []struct {
		name        string
		redirectURI string
		wantErr     bool
	}{
		{name: "configured url", redirectURI: "https://console.example.com/login/sso"},
		{name: "same host other path", redirectURI: "https://console.example.com/dashboard"},
		{name: "rooted relative path", redirectURI: "/dashboard"},
		{name: "other host", redirectURI: "https://evil.example.com/login/sso", wantErr: true},
		{name: "scheme relative host", redirectURI: "//evil.example.com/x", wantErr: true},
		{name: "triple slash host", redirectURI: "///evil.example.com/x", wantErr: true},
		{name: "backslash host", redirectURI: `/\evil.example.com/x`, wantErr: true},
		{name: "unrooted relative path", redirectURI: "dashboard", wantErr: true},
		{name: "javascript scheme", redirectURI: "javascript:alert(1)", wantErr: true},
		{name: "empty", redirectURI: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := h.validateRedirectURI(tt.redirectURI)
			if tt.wantErr {
				assert.Check(t, is.ErrorIs(err, ErrInvalidRedirectURI))

				return
			}

			assert.Check(t, err)
		})
	}
}
