package domain

import "testing"

func TestClaimKeyIdentifiesAClaimByItsWords(t *testing.T) {
	t.Parallel()
	const claim = "Le chômage a baissé de deux points."
	tests := []struct {
		name      string
		other     string
		sameClaim bool
	}{
		{name: "same text", other: claim, sameClaim: true},
		{name: "case and spacing differ", other: "  le CHÔMAGE a\nbaissé de  deux points. ", sameClaim: true},
		{name: "one word differs", other: "Le chômage a baissé de trois points."},
		{name: "opposite claim", other: "Le chômage n'a pas baissé de deux points."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ClaimKey(tc.other) == ClaimKey(claim); got != tc.sameClaim {
				t.Errorf("same key = %v, want %v", got, tc.sameClaim)
			}
		})
	}
}
