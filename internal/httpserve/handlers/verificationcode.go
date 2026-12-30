package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"math/big"
	"time"
)

const (
	// verificationCodeSpace is the number of distinct six digit verification codes
	verificationCodeSpace = 1000000
	// verificationCodeDigits is the number of digits in a verification code
	verificationCodeDigits = 6
	// verificationCodeSeparator separates the recipient hash from the code in the digest stored at rest
	verificationCodeSeparator = ":"
	// verificationCodeDuration is how long a verification code stays valid
	verificationCodeDuration = 10 * time.Minute
	// verificationCodeMaxAttempts is the number of failed verifications after which the code is invalidated
	verificationCodeMaxAttempts = 5
)

// verificationCodeHash returns the digest stored at rest for a verification code
// it covers the recipient the code was issued to, so a code only verifies together with that address
func verificationCodeHash(code, recipientHash string) []byte {
	sum := sha256.Sum256([]byte(recipientHash + verificationCodeSeparator + code))

	return sum[:]
}

// newVerificationCode generates a six digit verification code
func newVerificationCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(verificationCodeSpace))
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%0*d", verificationCodeDigits, n.Int64()), nil
}

// verificationCodePending reports whether a stored verification code exists and has not yet expired
func verificationCodePending(hash []byte, expiresAt *time.Time, now time.Time) bool {
	return len(hash) > 0 && expiresAt != nil && now.Before(*expiresAt)
}
