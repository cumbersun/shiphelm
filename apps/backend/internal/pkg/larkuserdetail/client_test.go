package larkuserdetail

import "testing"

func TestBuildSignature_orderAndSecret(t *testing.T) {
	secret := "your-signature-secret"
	params := map[string]string{
		"userId":    "user_id001",
		"timestamp": "1712976000000",
	}
	got := BuildSignature(secret, params)
	// echo -n 'timestamp=1712976000000&userId=user_id001&secret=your-signature-secret' | md5sum
	want := "e16d6612925abd22d76a43a86ea3c16c"
	if got != want {
		t.Fatalf("BuildSignature() = %q, want %q", got, want)
	}
}

func TestBuildSignature_ignoresEmptyAndSignatureKey(t *testing.T) {
	got := BuildSignature("s", map[string]string{
		"b":         "2",
		"a":         "1",
		"signature": "ignored",
		"empty":     "",
	})
	want := BuildSignature("s", map[string]string{"a": "1", "b": "2"})
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
