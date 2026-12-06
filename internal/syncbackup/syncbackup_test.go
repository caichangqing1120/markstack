package syncbackup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestArchiveEncryptDecryptAndTamperGuards(t *testing.T) {
	files := map[string][]byte{
		"preferences/settings.json": []byte(`{"dark":true}`),
		"workspace/notes/hello.md":  []byte("# Hello\nWorld\n"),
	}
	blob, err := BuildEncryptedArchive("strong-passphrase-2026", files)
	if err != nil {
		t.Fatal(err)
	}
	if string(blob[:len(archiveMagic)]) != archiveMagic {
		t.Fatalf("unexpected header %q", string(blob[:len(archiveMagic)]))
	}

	got, err := ExtractEncryptedArchive("strong-passphrase-2026", blob)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got["workspace/notes/hello.md"], files["workspace/notes/hello.md"]) {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}

	if _, err := ExtractEncryptedArchive("wrong-passphrase", blob); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("expected ErrWrongPassphrase, got %v", err)
	}

	tampered := bytes.Clone(blob)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := ExtractEncryptedArchive("strong-passphrase-2026", tampered); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("expected ErrWrongPassphrase on tamper, got %v", err)
	}

	if _, err := BuildEncryptedArchive("pass", map[string][]byte{"../escape.md": []byte("bad")}); !errors.Is(err, ErrUnsafeArchivePath) {
		t.Fatalf("expected ErrUnsafeArchivePath, got %v", err)
	}
}

func TestConfigAndSecretsPrivateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := StoreForPath(filepath.Join(dir, "private", "sync.json"))
	cfg := DefaultConfig()
	cfg.Provider = ProviderWebDAV
	cfg.WebDAVEndpoint = "https://dav.example.com/root"
	cfg.WebDAVUsername = "alice"
	secrets := Secrets{Passphrase: "secret-pass", WebDAVPassword: "dav-password"}

	if err := store.Save(cfg, secrets); err != nil {
		t.Fatal(err)
	}
	gotCfg, gotSec, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if gotCfg != cfg || gotSec != secrets {
		t.Fatalf("mismatch cfg=%+v sec=%+v", gotCfg, gotSec)
	}
	if info, err := os.Stat(store.SecretsFile()); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("secrets mode=%v err=%v", info, err)
	}
}

func TestWebDAVAndS3SyncRoundTrip(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	var lastAuth string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		lastAuth = r.Header.Get("Authorization")
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	blob, err := BuildEncryptedArchive("test-pass", map[string][]byte{"a.md": []byte("alpha")})
	if err != nil {
		t.Fatal(err)
	}

	davCfg := DefaultConfig()
	davCfg.Provider = ProviderWebDAV
	davCfg.WebDAVEndpoint = server.URL + "/remote.php/dav"
	davCfg.WebDAVUsername = "u1"
	davSec := Secrets{WebDAVPassword: "p1"}
	if err := PushWebDAV(context.Background(), davCfg, davSec, blob); err != nil {
		t.Fatal(err)
	}
	pulled, err := PullWebDAV(context.Background(), davCfg, davSec)
	if err != nil || !bytes.Equal(pulled, blob) {
		t.Fatalf("PullWebDAV mismatch err=%v len=%d", err, len(pulled))
	}

	s3Cfg := DefaultConfig()
	s3Cfg.Provider = ProviderS3
	s3Cfg.S3Endpoint = server.URL
	s3Cfg.S3Bucket = "notes-bucket"
	s3Cfg.S3Region = "us-east-1"
	s3Cfg.S3AccessKey = "AKIAEXAMPLE"
	s3Sec := Secrets{S3SecretKey: "SECRETKEYEXAMPLE"}
	if err := PushS3(context.Background(), s3Cfg, s3Sec, blob); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/") {
		t.Fatalf("expected SigV4 header, got %q", lastAuth)
	}
	pulledS3, err := PullS3(context.Background(), s3Cfg, s3Sec)
	if err != nil || !bytes.Equal(pulledS3, blob) {
		t.Fatalf("PullS3 mismatch err=%v", err)
	}
}

func TestGitPushAndPullRoundTripWithBareRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, string(out))
	}

	blob, err := BuildEncryptedArchive("git-pass", map[string][]byte{"note.md": []byte("# Git Sync\n")})
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Provider = ProviderGit
	cfg.GitRepoURL = bare
	cfg.GitBranch = "main"

	workPush := filepath.Join(t.TempDir(), "push-cache")
	if err := PushGit(context.Background(), cfg, Secrets{}, workPush, blob); err != nil {
		t.Fatalf("PushGit failed: %v", err)
	}
	workPull := filepath.Join(t.TempDir(), "pull-cache")
	pulled, err := PullGit(context.Background(), cfg, Secrets{}, workPull)
	if err != nil {
		t.Fatalf("PullGit failed: %v", err)
	}
	files, err := ExtractEncryptedArchive("git-pass", pulled)
	if err != nil || string(files["note.md"]) != "# Git Sync\n" {
		t.Fatalf("extracted files=%+v err=%v", files, err)
	}
}
