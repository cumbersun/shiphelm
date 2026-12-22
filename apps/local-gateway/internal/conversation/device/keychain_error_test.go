package device

import (
	"errors"
	"os/exec"
	"testing"
)

func TestKeychainReadFailureIsNotMistakenForMissingBinding(t *testing.T) {
	for _, code := range []string{"44", "1"} {
		err := exec.Command("/bin/sh", "-c", "exit "+code).Run()
		got := keychainReadError(err)
		if errors.Is(got, ErrCredentialsNotFound) != (code == "44") {
			t.Fatalf("exit %s classified incorrectly", code)
		}
	}
	if errors.Is(keychainReadError(errors.New("permission denied")), ErrCredentialsNotFound) {
		t.Fatal("read failure would overwrite existing binding")
	}
}
