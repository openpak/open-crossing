package model

import "testing"

func TestCodes(t *testing.T) {
	if got := FormatNumericCode("DA", 562877966692); got != "DA-5628-7796-6692" {
		t.Fatalf("FormatNumericCode = %q", got)
	}
	if got := NormalizeCode("da-5628 7796-6692"); got != "DA562877966692" {
		t.Fatalf("NormalizeCode = %q", got)
	}
	if got := NormalizeCode("RA-4785-1353-6699"); got != "RA478513536699" {
		t.Fatalf("NormalizeCode RA = %q", got)
	}
	if got := NormalizeCode("bad"); got != "" {
		t.Fatalf("NormalizeCode invalid = %q", got)
	}
	mo := EncodeDesignCode(123456789012)
	if len(mo) != 17 || mo[:3] != "MO-" {
		t.Fatalf("EncodeDesignCode = %q", mo)
	}
	if got := NormalizeCode(mo); got != CanonicalDesignCode(123456789012) {
		t.Fatalf("NormalizeCode MO = %q, want %q", got, CanonicalDesignCode(123456789012))
	}
	if got := FormatCode("DA562877966692"); got != "DA-5628-7796-6692" {
		t.Fatalf("FormatCode = %q", got)
	}
}
