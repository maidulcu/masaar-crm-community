package secretbox

import "testing"

func TestRoundTripAndPurposeSeparation(t *testing.T) {
	a, err := New("whatsapp-token", "key")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := a.Seal("EAAG-secret")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.Open(sealed); err != nil || got != "EAAG-secret" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	b, _ := New("other", "key")
	if _, err := b.Open(sealed); err == nil {
		t.Fatal("a box for another purpose opened the secret")
	}
	if _, err := New("x", ""); err == nil {
		t.Fatal("empty key accepted")
	}
}
