package syncbackup

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestSyncPreservesDisabledScopes(t *testing.T) {
	for _, provider := range []string{ProviderS3, ProviderWebDAV} {
		t.Run(provider, func(t *testing.T) {
			var mu sync.Mutex
			objects := map[string][]byte{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.Method {
				case http.MethodGet:
					data, ok := objects[r.URL.Path]
					if !ok {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(data)
				case http.MethodPut:
					objects[r.URL.Path], _ = io.ReadAll(r.Body)
					w.WriteHeader(http.StatusCreated)
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			cfg := DefaultConfig()
			cfg.Provider = provider
			cfg.S3Endpoint, cfg.S3Bucket, cfg.S3AccessKey = server.URL, "vault", "local-test"
			cfg.WebDAVEndpoint = server.URL
			cfg.SyncMediaAndRich = true
			cfg.DeviceID, cfg.DeviceName = "local", "Local"
			sec := Secrets{Passphrase: "scope-regression", S3SecretKey: "local-test"}
			files := map[string][]byte{
				"workspace/note.markdown":   []byte("# Note"),
				"workspace/cover.png":       []byte("image"),
				"workspace/rich.mh":         []byte("<p>Rich</p>"),
				"preferences/settings.json": []byte("{}"),
				"config/ai.json":            []byte("{}"),
			}
			now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
			initial, err := SyncBidirectional(context.Background(), cfg, sec, "", nil, files, now)
			if err != nil {
				t.Fatal(err)
			}
			cfg.SyncWorkspace, cfg.SyncMediaAndRich, cfg.SyncPreferences, cfg.SyncAIConfig = false, false, false, false
			got, err := SyncBidirectional(context.Background(), cfg, sec, "", initial.NextBaseline, nil, now.Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Tombstones) != 0 || len(got.ToDeleteRel) != 0 || len(got.ToWriteLocal) != 0 {
				t.Errorf("disabled scopes produced changes: tombstones=%v delete=%v write=%v", got.Tombstones, got.ToDeleteRel, got.ToWriteLocal)
			}
			if !reflect.DeepEqual(got.NextBaseline, initial.NextBaseline) {
				t.Errorf("disabled scopes changed the baseline: %v", got.NextBaseline)
			}
			remote, _, err := PullRemoteTree(context.Background(), cfg, sec, "")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(remote, files) {
				t.Errorf("disabled scopes removed remote data: got %v want %v", remote, files)
			}
		})
	}
}

func TestSyncScopesDistinguishKindsAndResumeOldBaseline(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SyncMediaAndRich = false
	cfg.DeviceID, cfg.DeviceName = "local", "Local"
	note, image, unknown := "workspace/note.mdx", "workspace/photo.png", "future/settings.json"
	base := map[string]string{note: ContentHash([]byte("base")), image: ContentHash([]byte("old image"))}
	remote := map[string][]byte{note: []byte("base"), image: []byte("remote image"), unknown: []byte("keep")}
	meta := RemoteTreeMeta{Tombstones: map[string]string{"workspace/deleted.png": "previous"}}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	disabled := mergeEnabledScopes(cfg, base, map[string][]byte{note: []byte("new note")}, remote, true, meta, now)
	if string(disabled.MergedRemote[image]) != "remote image" || string(disabled.MergedRemote[unknown]) != "keep" || disabled.NextBaseline[image] != base[image] {
		t.Fatalf("inactive kinds were changed: %+v", disabled)
	}
	if disabled.Tombstones["workspace/deleted.png"] != "previous" || len(disabled.ToWriteLocal) != 0 {
		t.Fatalf("inactive changes applied locally: %+v", disabled)
	}
	cfg.SyncMediaAndRich = true
	resumed := mergeEnabledScopes(cfg, disabled.NextBaseline, map[string][]byte{note: []byte("new note"), image: []byte("old image")}, disabled.MergedRemote, true, meta, now)
	if string(resumed.ToWriteLocal[image]) != "remote image" {
		t.Fatalf("reenabling scope did not use its old baseline: %+v", resumed)
	}
}
