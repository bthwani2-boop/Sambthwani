package currency

import "testing"

func TestReferenceValidation(t *testing.T) {
	valid := Reference{Code: "TST", PolicyID: "00000000-0000-0000-0000-000000000001", Version: 1}
	for _, c := range []struct {
		r    Reference
		want bool
	}{
		{valid, true},
		{Reference{Code: "tst", PolicyID: valid.PolicyID, Version: 1}, false},
		{Reference{Code: "TSTX", PolicyID: valid.PolicyID, Version: 1}, false},
		{Reference{Code: "TST", PolicyID: "bad", Version: 1}, false},
		{Reference{Code: "TST", PolicyID: valid.PolicyID, Version: 0}, false},
		{Reference{Code: "TST", PolicyID: valid.PolicyID, Version: -1}, false},
	} {
		if got := c.r.valid(); got != c.want {
			t.Fatalf("reference %#v got %t want %t", c.r, got, c.want)
		}
	}
}
