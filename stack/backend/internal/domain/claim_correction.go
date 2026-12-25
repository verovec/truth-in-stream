package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// ErrClaimNotFound is returned when a correction names a claim the video's
// stored analysis does not contain.
var ErrClaimNotFound = errors.New("claim not found")

// ErrInvalidClaimCorrection is wrapped by every rejection of a correction's
// content; the wrapping message says what is wrong and is safe to show.
var ErrInvalidClaimCorrection = errors.New("invalid claim correction")

// ClaimCorrection is a human's verdict on one claim of an analyzed video. It
// takes precedence over the pipeline's verdict, which stays stored untouched.
//
// The claim is named by its text, never by its id: ids are positions, and name
// another claim once the video is analyzed again.
type ClaimCorrection struct {
	ClaimText string
	Verdict   string
	Reason    string
	SourceURL string
}

// Key identifies the claim the correction is about.
func (c ClaimCorrection) Key() string {
	return ClaimKey(c.ClaimText)
}

// ClaimKey identifies a claim by what it says, ignoring letter case and
// spacing.
func ClaimKey(claimText string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(claimText), " "))
	digest := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(digest[:])
}
