package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestNativeCredentialStoreSmoke(t *testing.T) {
	if os.Getenv("MARKSTACK_TEST_NATIVE_SECRETS") != "1" {
		t.Skip("native vault smoke requires an explicit task-owned namespace opt-in")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	store := New("MarkStack-test-" + hex.EncodeToString(nonce[:]))
	for _, value := range []string{"中文\nexact bytes", strings.Repeat("v", 4096)} {
		if err := store.Set("fixture", value); err != nil {
			t.Fatalf("native vault Set: %v", err)
		}
		t.Cleanup(func() {
			if err := store.Delete("fixture"); err != nil {
				t.Errorf("native vault cleanup: %v", err)
			}
		})
		if got, ok, err := store.Get("fixture"); err != nil || !ok || got != value {
			t.Fatalf("native vault Get: bytes=%d present=%v err=%v", len(got), ok, err)
		}
	}
	if err := store.Delete("fixture"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get("fixture"); err != nil || ok {
		t.Fatalf("native vault Delete: present=%v err=%v", ok, err)
	}
}
