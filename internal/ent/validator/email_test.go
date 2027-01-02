package validator

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestEmailVerificationConfig_VerifyEmailAddress(t *testing.T) {
	tests := []struct {
		name      string
		config    EmailVerificationConfig
		email     string
		wantValid bool
		wantErr   bool
		emptyVal  bool
	}{
		{
			name: "valid corporate email",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: false,
					Free:       false,
					Role:       false,
				},
			},
			email:     "mitb@theopenlane.io",
			wantValid: true,
			wantErr:   false,
		},
		{
			name: "invalid syntax",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: false,
					Free:       false,
					Role:       false,
				},
			},
			email:     "lasso",
			wantValid: false,
			wantErr:   false,
		},
		{
			name: "disposable email not allowed",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: false,
					Free:       true,
					Role:       true,
				},
			},
			email:     "b23f6e80d0d86@temp-mail.org",
			wantValid: false,
			wantErr:   false,
		},
		{
			name: "disposable email allowed",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: true,
					Free:       true,
					Role:       true,
				},
			},
			email:     "b23f6e80d0d86@temp-mail.org",
			wantValid: true,
			wantErr:   false,
		},
		{
			name: "free email not allowed",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: true,
					Free:       false,
					Role:       true,
				},
			},
			email:     "user@gmail.com",
			wantValid: false,
			wantErr:   false,
		},
		{
			name: "role email not allowed",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: true,
					Free:       true,
					Role:       false,
				},
			},
			email:     "support@theopenlane.io",
			wantValid: false,
			wantErr:   false,
		},
		{
			name: "verification error on domain lookup",
			config: EmailVerificationConfig{
				Enabled: true,
				AllowedEmailTypes: AllowedEmailTypes{
					Disposable: true,
					Free:       true,
					Role:       true,
				},
			},
			email:     "user@company.com",
			wantValid: false,
			wantErr:   true,
		},
		{
			name: "not enabled",
			config: EmailVerificationConfig{
				Enabled: false,
			},
			email:     "user@company.com",
			wantValid: true,
			wantErr:   false,
			emptyVal:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verifier := tt.config.NewVerifier()
			got, res, err := verifier.VerifyEmailAddress(tt.email)

			if tt.wantErr {
				assert.Check(t, err != nil)
			} else {
				assert.Check(t, err)
			}

			assert.Check(t, is.Equal(tt.wantValid, got))

			if tt.wantValid && !tt.emptyVal {
				assert.Check(t, res != nil)
			} else {
				assert.Check(t, is.Nil(res))
			}
		})
	}
}

func TestEmailVerifier_IsBlockedSubdomain(t *testing.T) {

	cfg := EmailVerificationConfig{
		Enabled: true,
		BlockedDomains: []string{
			"icloud.com",
		},
	}

	verifier := cfg.NewVerifier()

	tests := []struct {
		domain string
	}{
		{
			domain: "mail.icloud.com",
		},
		{
			domain: "private.icloud.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			assert.Check(t, is.Equal(true, verifier.isBlockedSubdomain(tt.domain)))
		})
	}
}

func TestEmailVerifier_IsBlockedDomain(t *testing.T) {
	cfg := EmailVerificationConfig{Enabled: true, BlockedDomains: []string{"Blocked.example"}}

	verifier := cfg.NewVerifier()

	tests := []struct {
		domain string
		want   bool
	}{
		{domain: "blocked.example", want: true},
		{domain: "mail.blocked.example", want: true},
		{domain: "notblocked.example", want: false},
		{domain: "allowed.example", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.domain, func(t *testing.T) {
			assert.Check(t, is.Equal(verifier.IsBlockedDomain(tc.domain), tc.want))
		})
	}
}

func TestValidateNormalizedEmail(t *testing.T) {
	tests := []struct {
		name    string
		email   string
		wantErr bool
	}{
		{name: "bare lower case address", email: "mitb@example.com"},
		{name: "upper case local part", email: "MITB@example.com", wantErr: true},
		{name: "upper case domain", email: "mitb@Example.com", wantErr: true},
		{name: "display name", email: "Matt <mitb@example.com>", wantErr: true},
		{name: "angle brackets", email: "<mitb@example.com>", wantErr: true},
		{name: "surrounding space", email: " mitb@example.com", wantErr: true},
		{name: "not an address", email: "mitb", wantErr: true},
		{name: "empty", email: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateNormalizedEmail()(tt.email)
			assert.Check(t, is.Equal(tt.wantErr, err != nil))
		})
	}
}
