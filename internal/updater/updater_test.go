package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
	"markstack/internal/buildinfo"
)

func TestMain(testingMain *testing.M) {
	if handled, err := RunPatchHelper(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(testingMain.Run())
}

func TestHTTPSUpdate(t *testing.T) {
	for _, scenario := range []string{"patch", "beta-patch", "cross-channel-full", "cross-channel-equal", "cross-channel-older", "wrong-channel", "wrong-channel-stable", "feed-missing", "fallback", "no-patch", "bad-signature", "cancel-resume", "bad-checksum"} {
		t.Run(scenario, func(t *testing.T) {
			public, private, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			patchBody := fixturePatch(t, scenario == "fallback")
			fullBody := bytes.Repeat([]byte("full archive content"), 128)
			var feed, signature []byte
			var patchHits, fullHits, resumed atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				switch request.URL.Path {
				case "/latest.json":
					if scenario == "feed-missing" {
						http.NotFound(writer, request)
						return
					}
					_, _ = writer.Write(feed)
				case "/latest.json.sig":
					_, _ = writer.Write(signature)
				case "/delta":
					patchHits.Add(1)
					_, _ = writer.Write(patchBody)
				case "/full":
					attempt := fullHits.Add(1)
					if scenario == "cancel-resume" && attempt == 1 {
						writer.Header().Set("Content-Length", fmt.Sprint(len(fullBody)))
						_, _ = writer.Write(fullBody[:40])
						writer.(http.Flusher).Flush()
						<-request.Context().Done()
						return
					}
					if request.Header.Get("Range") != "" {
						resumed.Add(1)
					}
					body := fullBody
					if scenario == "bad-checksum" {
						body = bytes.Repeat([]byte("x"), len(body))
					}
					http.ServeContent(writer, request, "full", time.Time{}, bytes.NewReader(body))
				default:
					http.NotFound(writer, request)
				}
			}))
			defer server.Close()
			format := map[string]string{"darwin": update.FormatZIP, "windows": update.FormatNSIS, "linux": update.FormatTarGz}[runtime.GOOS]
			if format == "" {
				t.Skip("unsupported platform")
			}
			full := update.Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, Format: format, URL: server.URL + "/full", Size: int64(len(fullBody)), SHA256: digest(fullBody)}
			assets := []update.Asset{full}
			crossChannel := scenario == "cross-channel-full" || scenario == "cross-channel-equal" || scenario == "cross-channel-older"
			wantPatch := scenario == "patch" || scenario == "beta-patch" || scenario == "fallback" || crossChannel
			if wantPatch {
				patchAsset := full
				if runtime.GOOS == "windows" {
					patchAsset.Format, patchAsset.URL = update.FormatZIP, server.URL+"/portable"
				}
				patchAsset.Patches = []update.Patch{{FromVersion: "0.1.0", URL: server.URL + "/delta", Size: int64(len(patchBody)), SHA256: digest(patchBody)}}
				if runtime.GOOS == "windows" {
					assets = append(assets, patchAsset)
				} else {
					assets[0] = patchAsset
				}
			}
			channel := "stable"
			if scenario == "beta-patch" {
				channel = "beta"
			}
			if crossChannel {
				channel = "beta"
			}
			feedChannel := channel
			if scenario == "wrong-channel" {
				channel, feedChannel = "beta", "stable"
			} else if scenario == "wrong-channel-stable" {
				channel, feedChannel = "stable", "beta"
			}
			latestVersion := "0.2.0"
			if scenario == "cross-channel-equal" {
				latestVersion = "0.1.0"
			} else if scenario == "cross-channel-older" {
				latestVersion = "0.0.9"
			}
			feed, err = json.Marshal(update.Feed{Schema: update.SchemaVersion, App: buildinfo.AppID, Channel: feedChannel, Latest: update.Release{Version: latestVersion, Assets: assets}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "bad-signature" {
				signature = []byte(base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize)))
			} else {
				signed, err := update.Sign(feed, private)
				if err != nil {
					t.Fatal(err)
				}
				signature = []byte(signed)
			}
			updates := filepath.Join(t.TempDir(), "MarkStack", "updates")
			installedChannel := channel
			if crossChannel {
				installedChannel = "stable"
			}
			client, err := New(Config{FeedURL: server.URL + "/latest.json", PublicKey: base64.StdEncoding.EncodeToString(public), Version: "0.1.0", Channel: channel, InstalledChannel: installedChannel, Directory: updates, HTTP: server.Client()})
			if err != nil {
				t.Fatal(err)
			}
			if wantPatch {
				client.executable = patchHelperExecutable(t)
			}
			offer, err := client.Check(t.Context())
			if scenario == "bad-signature" {
				if !errors.Is(err, update.ErrSignature) || offer != nil {
					t.Fatalf("tampered signature: %+v, %v", offer, err)
				}
				return
			}
			if scenario == "feed-missing" {
				if !errors.Is(err, ErrNoRelease) || offer != nil {
					t.Fatalf("missing selected feed: %+v, %v", offer, err)
				}
				return
			}
			if scenario == "wrong-channel" || scenario == "wrong-channel-stable" {
				if !errors.Is(err, update.ErrManifest) || offer != nil {
					t.Fatalf("cross-channel offer: %+v, %v", offer, err)
				}
				return
			}
			if scenario == "cross-channel-older" {
				if err != nil || offer != nil {
					t.Fatalf("cross-channel downgrade offer: %+v, %v", offer, err)
				}
				return
			}
			if err != nil || offer == nil || offer.Version != latestVersion || offer.FullSize != full.Size || (offer.PatchSize > 0) != (wantPatch && !crossChannel) {
				t.Fatalf("offer = %+v, %v", offer, err)
			}
			if scenario == "cancel-resume" {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				_, err := client.Prepare(ctx, offer, func(progress Progress) {
					if progress.Done > 0 {
						cancel()
					}
				})
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel: %v", err)
				}
			}
			prepared, err := client.Prepare(t.Context(), offer, nil)
			if scenario == "bad-checksum" {
				if !errors.Is(err, update.ErrChecksum) || prepared != nil {
					t.Fatalf("bad checksum: %v, %v", prepared, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer prepared.Close()
			if scenario == "patch" || scenario == "beta-patch" {
				payload := prepared.options.Payload
				relative, _ := filepath.Rel(updates, payload)
				body, err := os.ReadFile(filepath.Join(payload, filepath.FromSlash(patchProgram())))
				if payload == "" || strings.HasPrefix(relative, "..") || err != nil || string(body) != "replacement" || fullHits.Load() != 0 {
					t.Fatalf("delta payload=%q body=%q, err=%v; full hits=%d", payload, body, err, fullHits.Load())
				}
			} else if prepared.options.Artifact == "" || prepared.options.Asset.Format != format || fullHits.Load() == 0 {
				t.Fatalf("full not used: %+v", prepared.options)
			}
			if wantPatch && !crossChannel && patchHits.Load() != 1 {
				t.Fatalf("patch hits = %d", patchHits.Load())
			}
			if crossChannel && patchHits.Load() != 0 {
				t.Fatalf("cross-channel update fetched a patch: %d", patchHits.Load())
			}
			if scenario == "cancel-resume" && resumed.Load() != 1 {
				t.Fatal("download did not resume with Range")
			}
		})
	}
}

func digest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

func patchProgram() string {
	switch runtime.GOOS {
	case "darwin":
		return "Contents/MacOS/markstack"
	case "windows":
		return "markstack.exe"
	default:
		return "markstack"
	}
}

func fixturePatch(t *testing.T, wrongBase bool) []byte {
	t.Helper()
	body := []byte("replacement")
	kind := map[string]string{"darwin": "app", "windows": "dir", "linux": "file"}[runtime.GOOS]
	entry := update.PatchFile{Path: patchProgram(), Mode: 0755, Size: int64(len(body)), SHA256: digest(body), Op: "new", Blob: "files/program"}
	if wrongBase {
		entry.Path, entry.Op, entry.Blob = "missing-old-file", "same", ""
	}
	manifest, err := json.Marshal(update.PatchManifest{Schema: update.PatchSchema, App: buildinfo.AppID, FromVersion: "0.1.0", ToVersion: "0.2.0", OS: runtime.GOOS, Arch: runtime.GOARCH, Payload: kind, Files: []update.PatchFile{entry}})
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(gz)
	write := func(name string, value []byte) {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(value))}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(value); err != nil {
			t.Fatal(err)
		}
	}
	write("patch.json", manifest)
	if !wrongBase {
		write(entry.Blob, body)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func patchHelperExecutable(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "darwin" {
		return self
	}
	root := filepath.Join(t.TempDir(), "MarkStack.app")
	path := filepath.Join(root, filepath.FromSlash(patchProgram()))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestManagedInstallIsNotQuit(t *testing.T) {
	client := &Client{install: func(options update.InstallOptions, quit func()) error {
		return fmt.Errorf("dpkg: %w", update.ErrManagedExternally)
	}}
	prepared := &Prepared{owner: client}
	err := client.Install(prepared, func() { t.Error("external update must not quit") })
	if !errors.Is(err, update.ErrManagedExternally) {
		t.Fatalf("managed install error: %v", err)
	}
}

func TestOfficialMirrorDerivationAndURLRewriteSecurity(t *testing.T) {
	if got := NormalizeSource("cnb"); got != SourceCNB {
		t.Fatalf("NormalizeSource(cnb) = %q", got)
	}
	if got := NormalizeSource(" CNB "); got != SourceCNB {
		t.Fatalf("NormalizeSource( CNB ) = %q", got)
	}
	for _, raw := range []string{"", "github", "GitHub", "unknown"} {
		if got := NormalizeSource(raw); got != SourceGitHub {
			t.Fatalf("NormalizeSource(%q) = %q, want github", raw, got)
		}
	}

	mirrorPairs := [][2]string{
		{
			"https://github.com/caichangqing1120/markstack/releases/latest/download/latest.json",
			"https://cnb.cool/caichangqing1120/markstack/-/releases/latest/download/latest.json",
		},
		{
			"https://github.com/caichangqing1120/markstack/releases/download/beta/latest.json",
			"https://cnb.cool/caichangqing1120/markstack/-/releases/download/beta/latest.json",
		},
	}
	for _, pair := range mirrorPairs {
		if got := deriveOfficialMirrorFeedURL(pair[0]); got != pair[1] {
			t.Fatalf("deriveOfficialMirrorFeedURL(%q) = %q, want %q", pair[0], got, pair[1])
		}
		if got := deriveOfficialMirrorFeedURL(pair[1]); got != pair[0] {
			t.Fatalf("deriveOfficialMirrorFeedURL(%q) = %q, want %q", pair[1], got, pair[0])
		}
	}
	for _, nonOfficial := range []string{
		"https://127.0.0.1:8443/latest.json",
		"https://127.0.0.1:8443/releases/latest/download/latest.json",
		"https://github.com/other/markstack/releases/latest/download/latest.json",
		"http://github.com/caichangqing1120/markstack/releases/latest/download/latest.json",
		"https://github.com/caichangqing1120/markstack/releases/download/../beta/latest.json",
		"https://github.com/caichangqing1120/markstack/releases/download/beta%2f..%2fstable/latest.json",
	} {
		if got := deriveOfficialMirrorFeedURL(nonOfficial); got != "" {
			t.Fatalf("unexpected mirror derived for %q: %q", nonOfficial, got)
		}
	}

	// Verify official GitHub feed auto-derives CNB mirror and orders endpoints according to Source / SetSource.
	public, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := New(Config{
		FeedURL:   "https://github.com/caichangqing1120/markstack/releases/latest/download/latest.json",
		PublicKey: base64.StdEncoding.EncodeToString(public),
		Version:   "0.1.0",
		Channel:   "stable",
		Source:    SourceCNB,
		Directory: filepath.Join(t.TempDir(), "updates"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if cli.Source() != SourceCNB {
		t.Fatalf("Source() = %q, want cnb", cli.Source())
	}
	ordered := cli.orderedEndpoints()
	if len(ordered) != 2 || ordered[0].source != SourceCNB || !strings.HasPrefix(ordered[0].feedURL, cnbReleaseBase) || ordered[1].source != SourceGitHub || !strings.HasPrefix(ordered[1].feedURL, githubReleaseBase) {
		t.Fatalf("ordered endpoints for CNB = %+v", ordered)
	}
	cli.SetSource(SourceGitHub)
	ordered = cli.orderedEndpoints()
	if len(ordered) != 2 || ordered[0].source != SourceGitHub || !strings.HasPrefix(ordered[0].feedURL, githubReleaseBase) || ordered[1].source != SourceCNB {
		t.Fatalf("ordered endpoints after SetSource(github) = %+v", ordered)
	}

	// Strict rewrite tests (bidirectional valid + adversarial path-traversal rejections).
	validRewrites := []struct {
		rawURL, base, want string
	}{
		{
			"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/MarkStack-0.7.0-darwin-arm64.zip",
			cnbReleaseBase,
			"https://cnb.cool/caichangqing1120/markstack/-/releases/download/v0.7.0/MarkStack-0.7.0-darwin-arm64.zip",
		},
		{
			"https://cnb.cool/caichangqing1120/markstack/-/releases/download/v0.7.0/MarkStack-0.7.0-darwin-arm64.zip.0.6.0.patch",
			githubReleaseBase,
			"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/MarkStack-0.7.0-darwin-arm64.zip.0.6.0.patch",
		},
		{
			"https://github.com/caichangqing1120/markstack/releases/download/beta-v0.8.0/release-notes.md",
			cnbReleaseBase,
			"https://cnb.cool/caichangqing1120/markstack/-/releases/download/beta-v0.8.0/release-notes.md",
		},
	}
	for _, tc := range validRewrites {
		got, ok := rewriteReleaseDownloadURL(tc.rawURL, tc.base)
		if !ok || got != tc.want {
			t.Fatalf("rewriteReleaseDownloadURL(%q, %q) = (%q, %v), want (%q, true)", tc.rawURL, tc.base, got, ok, tc.want)
		}
	}

	rejectedRewrites := []struct {
		rawURL, base string
	}{
		{"https://github.com/caichangqing1120/markstack/releases/download/../v0.7.0/app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/%2e%2e/app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/..app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/..%2fapp.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/..%5capp.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/a\\b.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/sub/app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download//app.zip", cnbReleaseBase},
		{"http://github.com/caichangqing1120/markstack/releases/download/v0.7.0/app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/app.zip", "http://cnb.cool/caichangqing1120/markstack/-/releases"},
		{"https://user@github.com/caichangqing1120/markstack/releases/download/v0.7.0/app.zip", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/download/v0.7.0/app.zip?next=evil", cnbReleaseBase},
		{"https://github.com/caichangqing1120/markstack/releases/tag/v0.7.0", cnbReleaseBase},
	}
	for _, tc := range rejectedRewrites {
		if got, ok := rewriteReleaseDownloadURL(tc.rawURL, tc.base); ok {
			t.Fatalf("expected rewrite rejection for (%q, %q), got %q", tc.rawURL, tc.base, got)
		}
	}
}

type mirrorServerBehavior struct {
	feedStatus     int
	sigTamper      bool
	notesStatus    int
	notesBody      string
	patchStatus    int
	patchTamper    bool
	fullStatus     int
	fullTamper     bool
	fullDropAfter  int
	hangFeed       bool
	hangDownload   bool
	blockUntilDone chan struct{}
}

type mirrorHitCounts struct {
	feed, sig, notes, patch, full, total atomic.Int32
}

func TestBidirectionalDualSourceFallback(t *testing.T) {
	format := map[string]string{"darwin": update.FormatZIP, "windows": update.FormatNSIS, "linux": update.FormatTarGz}[runtime.GOOS]
	if format == "" {
		t.Skip("unsupported platform")
	}
	fullFilename := map[string]string{
		"darwin":  "MarkStack-0.2.0-darwin-arm64.zip",
		"windows": "MarkStack-0.2.0-windows-amd64-setup.exe",
		"linux":   "MarkStack-0.2.0-linux-amd64.tar.gz",
	}[runtime.GOOS]
	patchFilename := fullFilename + ".0.1.0.patch"
	if runtime.GOOS == "windows" {
		patchFilename = "MarkStack-0.2.0-windows-amd64.zip.0.1.0.patch"
	}

	type mirrorRig struct {
		publicKey           string
		privateKey          ed25519.PrivateKey
		githubSrv, cnbSrv   *httptest.Server
		httpClient          *http.Client
		ghHits, cnbHits     mirrorHitCounts
		ghCfg, cnbCfg       atomic.Pointer[mirrorServerBehavior]
		patchBody, fullBody []byte
		feedBytes, sigBytes []byte
		buildFeed           func(version string, includePatch, wrongPatchBase bool)
	}

	newRig := func(t *testing.T) *mirrorRig {
		t.Helper()
		pub, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		rig := &mirrorRig{
			publicKey:  base64.StdEncoding.EncodeToString(pub),
			privateKey: priv,
			patchBody:  fixturePatch(t, false),
			fullBody:   bytes.Repeat([]byte("verified-release-archive-bytes-"), 96),
		}
		rig.ghCfg.Store(&mirrorServerBehavior{notesBody: "## MarkStack v0.2.0\n- GitHub release notes\n"})
		rig.cnbCfg.Store(&mirrorServerBehavior{notesBody: "## MarkStack v0.2.0\n- CNB release notes\n"})

		makeHandler := func(prefix string, cfgPtr *atomic.Pointer[mirrorServerBehavior], hits *mirrorHitCounts) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				hits.total.Add(1)
				cfg := cfgPtr.Load()
				switch r.URL.Path {
				case prefix + "/latest/download/latest.json":
					hits.feed.Add(1)
					if cfg.blockUntilDone != nil {
						close(cfg.blockUntilDone)
						<-r.Context().Done()
						return
					}
					if cfg.hangFeed {
						<-r.Context().Done()
						return
					}
					if cfg.feedStatus != 0 && cfg.feedStatus != http.StatusOK {
						w.WriteHeader(cfg.feedStatus)
						return
					}
					_, _ = w.Write(rig.feedBytes)
				case prefix + "/latest/download/latest.json.sig":
					hits.sig.Add(1)
					if cfg.sigTamper {
						_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))))
						return
					}
					_, _ = w.Write(rig.sigBytes)
				case prefix + "/download/v0.2.0/release-notes.md":
					hits.notes.Add(1)
					if cfg.notesStatus != 0 && cfg.notesStatus != http.StatusOK {
						w.WriteHeader(cfg.notesStatus)
						return
					}
					w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
					_, _ = w.Write([]byte(cfg.notesBody))
				case prefix + "/download/v0.2.0/" + patchFilename:
					hits.patch.Add(1)
					if cfg.blockUntilDone != nil {
						close(cfg.blockUntilDone)
						<-r.Context().Done()
						return
					}
					if cfg.hangDownload {
						<-r.Context().Done()
						return
					}
					if cfg.patchStatus != 0 && cfg.patchStatus != http.StatusOK {
						w.WriteHeader(cfg.patchStatus)
						return
					}
					body := rig.patchBody
					if cfg.patchTamper {
						body = bytes.Repeat([]byte("p"), len(body))
					}
					http.ServeContent(w, r, patchFilename, time.Time{}, bytes.NewReader(body))
				case prefix + "/download/v0.2.0/" + fullFilename:
					hits.full.Add(1)
					if cfg.blockUntilDone != nil {
						close(cfg.blockUntilDone)
						<-r.Context().Done()
						return
					}
					if cfg.hangDownload {
						<-r.Context().Done()
						return
					}
					if cfg.fullStatus != 0 && cfg.fullStatus != http.StatusOK {
						w.WriteHeader(cfg.fullStatus)
						return
					}
					body := rig.fullBody
					if cfg.fullTamper {
						body = bytes.Repeat([]byte("z"), len(body))
					}
					if cfg.fullDropAfter > 0 && cfg.fullDropAfter < len(body) {
						w.Header().Set("Content-Length", fmt.Sprint(len(body)))
						_, _ = w.Write(body[:cfg.fullDropAfter])
						if flusher, ok := w.(http.Flusher); ok {
							flusher.Flush()
						}
						// Close connection abruptly by panicking with http.ErrAbortHandler.
						panic(http.ErrAbortHandler)
					}
					http.ServeContent(w, r, fullFilename, time.Time{}, bytes.NewReader(body))
				default:
					http.NotFound(w, r)
				}
			}
		}

		rig.githubSrv = httptest.NewTLSServer(makeHandler("/caichangqing1120/markstack/releases", &rig.ghCfg, &rig.ghHits))
		rig.cnbSrv = httptest.NewTLSServer(makeHandler("/caichangqing1120/markstack/-/releases", &rig.cnbCfg, &rig.cnbHits))
		t.Cleanup(rig.githubSrv.Close)
		t.Cleanup(rig.cnbSrv.Close)

		pool := x509.NewCertPool()
		pool.AddCert(rig.githubSrv.Certificate())
		pool.AddCert(rig.cnbSrv.Certificate())
		rig.httpClient = &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: pool},
			},
		}

		rig.buildFeed = func(version string, includePatch, wrongPatchBase bool) {
			rig.patchBody = fixturePatch(t, wrongPatchBase)
			ghRelBase := rig.githubSrv.URL + "/caichangqing1120/markstack/releases"
			full := update.Asset{
				OS:     runtime.GOOS,
				Arch:   runtime.GOARCH,
				Format: format,
				URL:    ghRelBase + "/download/v0.2.0/" + fullFilename,
				Size:   int64(len(rig.fullBody)),
				SHA256: digest(rig.fullBody),
			}
			assets := []update.Asset{full}
			if includePatch {
				patchAsset := full
				if runtime.GOOS == "windows" {
					patchAsset.Format = update.FormatZIP
					patchAsset.URL = ghRelBase + "/download/v0.2.0/MarkStack-0.2.0-windows-amd64.zip"
				}
				patchAsset.Patches = []update.Patch{{
					FromVersion: "0.1.0",
					URL:         ghRelBase + "/download/v0.2.0/" + patchFilename,
					Size:        int64(len(rig.patchBody)),
					SHA256:      digest(rig.patchBody),
				}}
				if runtime.GOOS == "windows" {
					assets = append(assets, patchAsset)
				} else {
					assets[0] = patchAsset
				}
			}
			rawFeed, err := json.Marshal(update.Feed{
				Schema:  update.SchemaVersion,
				App:     buildinfo.AppID,
				Channel: "stable",
				Latest: update.Release{
					Version:  version,
					NotesURL: ghRelBase + "/download/v0.2.0/release-notes.md",
					Assets:   assets,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			sig, err := update.Sign(rawFeed, rig.privateKey)
			if err != nil {
				t.Fatal(err)
			}
			rig.feedBytes = rawFeed
			rig.sigBytes = []byte(sig)
		}
		rig.buildFeed("0.2.0", true, false)
		return rig
	}

	newClient := func(t *testing.T, rig *mirrorRig, source string, timeout time.Duration) *Client {
		t.Helper()
		cli, err := New(Config{
			Version:        "0.1.0",
			Channel:        "stable",
			FeedURL:        rig.githubSrv.URL + "/caichangqing1120/markstack/releases/latest/download/latest.json",
			MirrorFeedURL:  rig.cnbSrv.URL + "/caichangqing1120/markstack/-/releases/latest/download/latest.json",
			Source:         source,
			AttemptTimeout: timeout,
			PublicKey:      rig.publicKey,
			Directory:      filepath.Join(t.TempDir(), "MarkStack", "updates"),
			HTTP:           rig.httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		cli.executable = patchHelperExecutable(t)
		return cli
	}

	t.Run("cnb-selected-healthy-hits-cnb-only-for-patch-full-and-notes", func(t *testing.T) {
		for _, includePatch := range []bool{true, false} {
			rig := newRig(t)
			rig.buildFeed("0.2.0", includePatch, false)
			cli := newClient(t, rig, SourceCNB, 2*time.Second)

			offer, err := cli.Check(t.Context())
			if err != nil || offer == nil {
				t.Fatalf("Check(includePatch=%v): offer=%+v err=%v", includePatch, offer, err)
			}
			if offer.SourceUsed != SourceCNB || offer.FallbackUsed || !strings.Contains(offer.Notes, "CNB release notes") {
				t.Fatalf("offer = %+v", offer)
			}
			var lastProgress Progress
			prepared, err := cli.Prepare(t.Context(), offer, func(p Progress) { lastProgress = p })
			if err != nil {
				t.Fatalf("Prepare(includePatch=%v): %v", includePatch, err)
			}
			defer prepared.Close()
			if prepared.SourceUsed != SourceCNB || prepared.FallbackUsed || lastProgress.Source != SourceCNB || lastProgress.Fallback {
				t.Fatalf("prepared=%+v progress=%+v", prepared, lastProgress)
			}
			if rig.ghHits.total.Load() != 0 {
				t.Fatalf("expected 0 requests to GitHub when CNB is healthy, got %d", rig.ghHits.total.Load())
			}
			if includePatch && (rig.cnbHits.patch.Load() != 1 || rig.cnbHits.full.Load() != 0) {
				t.Fatalf("expected delta patch from CNB only, patch=%d full=%d", rig.cnbHits.patch.Load(), rig.cnbHits.full.Load())
			}
			if !includePatch && rig.cnbHits.full.Load() != 1 {
				t.Fatalf("expected full archive from CNB, full=%d", rig.cnbHits.full.Load())
			}
		}
	})

	t.Run("up-to-date-primary-returns-immediately-without-hitting-secondary", func(t *testing.T) {
		rig := newRig(t)
		rig.buildFeed("0.1.0", false, false)
		cli := newClient(t, rig, SourceCNB, 2*time.Second)
		offer, err := cli.Check(t.Context())
		if err != nil || offer != nil {
			t.Fatalf("up-to-date Check = (%+v, %v), want (nil, nil)", offer, err)
		}
		if rig.ghHits.total.Load() != 0 {
			t.Fatalf("up-to-date primary hit secondary %d times", rig.ghHits.total.Load())
		}
	})

	t.Run("cnb-down-502-refused-and-timeout-fallback-to-github", func(t *testing.T) {
		for _, mode := range []string{"502-patch", "502-full", "connection-refused", "timeout"} {
			t.Run(mode, func(t *testing.T) {
				rig := newRig(t)
				rig.buildFeed("0.2.0", mode == "502-patch", false)
				timeout := 2 * time.Second
				switch mode {
				case "502-patch", "502-full":
					rig.cnbCfg.Store(&mirrorServerBehavior{
						feedStatus:  http.StatusBadGateway,
						notesStatus: http.StatusBadGateway,
						patchStatus: http.StatusBadGateway,
						fullStatus:  http.StatusBadGateway,
					})
				case "connection-refused":
					rig.cnbSrv.Close()
				case "timeout":
					timeout = 60 * time.Millisecond
					rig.cnbCfg.Store(&mirrorServerBehavior{hangFeed: true, hangDownload: true})
				}

				cli := newClient(t, rig, SourceCNB, timeout)
				offer, err := cli.Check(t.Context())
				if err != nil || offer == nil {
					t.Fatalf("Check(%s): offer=%+v err=%v", mode, offer, err)
				}
				if !offer.FallbackUsed || offer.SourceUsed != SourceGitHub || !strings.Contains(offer.Notes, "GitHub release notes") {
					t.Fatalf("Check(%s) offer=%+v", mode, offer)
				}

				var sawFallbackProgress atomic.Bool
				prepared, err := cli.Prepare(t.Context(), offer, func(p Progress) {
					if p.Fallback && p.Source == SourceGitHub {
						sawFallbackProgress.Store(true)
					}
				})
				if err != nil {
					t.Fatalf("Prepare(%s): %v", mode, err)
				}
				defer prepared.Close()
				if !prepared.FallbackUsed || prepared.SourceUsed != SourceGitHub || !sawFallbackProgress.Load() {
					t.Fatalf("Prepare(%s) prepared=%+v sawFallback=%v", mode, prepared, sawFallbackProgress.Load())
				}
			})
		}
	})

	t.Run("github-down-check-or-fails-mid-prepare-fallback-to-cnb", func(t *testing.T) {
		// 1. GitHub down during Check -> falls back to CNB for Check and Prepare.
		rig1 := newRig(t)
		rig1.ghCfg.Store(&mirrorServerBehavior{
			feedStatus:  http.StatusBadGateway,
			patchStatus: http.StatusInternalServerError,
			fullStatus:  http.StatusInternalServerError,
		})
		cli1 := newClient(t, rig1, SourceGitHub, 2*time.Second)
		offer1, err := cli1.Check(t.Context())
		if err != nil || offer1 == nil || !offer1.FallbackUsed || offer1.SourceUsed != SourceCNB {
			t.Fatalf("GitHub down Check: offer=%+v err=%v", offer1, err)
		}
		prep1, err := cli1.Prepare(t.Context(), offer1, nil)
		if err != nil || !prep1.FallbackUsed || prep1.SourceUsed != SourceCNB {
			t.Fatalf("GitHub down Prepare: prep=%+v err=%v", prep1, err)
		}
		prep1.Close()

		// 2. GitHub healthy for Check (with Notes 500 falling back to CNB notes!), then fails Prepare (.patch 500 -> CNB .patch succeeds).
		rig2 := newRig(t)
		rig2.ghCfg.Store(&mirrorServerBehavior{notesStatus: http.StatusInternalServerError})
		cli2 := newClient(t, rig2, SourceGitHub, 2*time.Second)
		offer2, err := cli2.Check(t.Context())
		if err != nil || offer2 == nil || offer2.FallbackUsed || offer2.SourceUsed != SourceGitHub {
			t.Fatalf("GitHub healthy Check: offer=%+v err=%v", offer2, err)
		}
		if !strings.Contains(offer2.Notes, "CNB release notes") {
			t.Fatalf("expected NotesURL fallback to CNB, got %q", offer2.Notes)
		}
		rig2.ghCfg.Store(&mirrorServerBehavior{
			patchStatus: http.StatusInternalServerError,
			fullStatus:  http.StatusInternalServerError,
		})
		prep2, err := cli2.Prepare(t.Context(), offer2, nil)
		if err != nil || !prep2.FallbackUsed || prep2.SourceUsed != SourceCNB {
			t.Fatalf("GitHub delta fail -> CNB fallback: prep=%+v err=%v", prep2, err)
		}
		prep2.Close()

		// 3. GitHub healthy for Check, then BOTH .patch (500 on GitHub + wrong base so it falls through to full) AND full archive (mid-stream disconnect / 500 on GitHub) fall back to CNB!
		rig3 := newRig(t)
		rig3.buildFeed("0.2.0", true, true)
		cli3 := newClient(t, rig3, SourceGitHub, 2*time.Second)
		offer3, err := cli3.Check(t.Context())
		if err != nil || offer3 == nil {
			t.Fatalf("rig3 Check: %+v, %v", offer3, err)
		}
		rig3.ghCfg.Store(&mirrorServerBehavior{
			patchStatus:   http.StatusInternalServerError,
			fullDropAfter: 64,
		})
		prep3, err := cli3.Prepare(t.Context(), offer3, nil)
		if err != nil || !prep3.FallbackUsed || prep3.SourceUsed != SourceCNB || prep3.options.Artifact == "" {
			t.Fatalf("GitHub mid-stream full fail -> CNB resume fallback: prep=%+v err=%v", prep3, err)
		}
		prep3.Close()
	})

	t.Run("switch-source-after-check-downloads-from-new-source-first", func(t *testing.T) {
		rig := newRig(t)
		cli := newClient(t, rig, SourceGitHub, 2*time.Second)
		offer, err := cli.Check(t.Context())
		if err != nil || offer == nil || offer.SourceUsed != SourceGitHub {
			t.Fatalf("Check on GitHub: %+v, %v", offer, err)
		}
		ghTotalAfterCheck := rig.ghHits.total.Load()

		// User switches preferred source to CNB right before clicking Download.
		cli.SetSource(SourceCNB)
		if cli.Source() != SourceCNB {
			t.Fatalf("Source() = %q, want cnb", cli.Source())
		}
		prepared, err := cli.Prepare(t.Context(), offer, nil)
		if err != nil {
			t.Fatalf("Prepare after SetSource(cnb): %v", err)
		}
		defer prepared.Close()
		if prepared.SourceUsed != SourceCNB || prepared.FallbackUsed {
			t.Fatalf("expected CNB as primary after SetSource, got %+v", prepared)
		}
		if rig.ghHits.total.Load() != ghTotalAfterCheck {
			t.Fatalf("GitHub received %d extra requests after switching to CNB", rig.ghHits.total.Load()-ghTotalAfterCheck)
		}
		if rig.cnbHits.patch.Load() != 1 {
			t.Fatalf("CNB patch hits = %d, want 1", rig.cnbHits.patch.Load())
		}
	})

	t.Run("both-sources-down-names-both-sources", func(t *testing.T) {
		// Both down during Check.
		rig := newRig(t)
		rig.cnbCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusBadGateway})
		rig.ghCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusServiceUnavailable})
		cli := newClient(t, rig, SourceCNB, 2*time.Second)
		offer, err := cli.Check(t.Context())
		if offer != nil || err == nil || !errors.Is(err, ErrAllSourcesFailed) || !strings.Contains(err.Error(), "cnb") || !strings.Contains(err.Error(), "github") {
			t.Fatalf("both Check failed: offer=%+v err=%v", offer, err)
		}

		// Both return 404 -> ErrNoRelease; only one 404 + other 502 -> ErrAllSourcesFailed (not ErrNoRelease).
		rig.cnbCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusNotFound})
		rig.ghCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusNotFound})
		if _, err := cli.Check(t.Context()); !errors.Is(err, ErrNoRelease) {
			t.Fatalf("both 404 = %v, want ErrNoRelease", err)
		}
		rig.ghCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusBadGateway})
		if _, err := cli.Check(t.Context()); !errors.Is(err, ErrAllSourcesFailed) || errors.Is(err, ErrNoRelease) {
			t.Fatalf("404 + 502 = %v, want ErrAllSourcesFailed without ErrNoRelease", err)
		}

		// Both down during Prepare.
		rig2 := newRig(t)
		rig2.buildFeed("0.2.0", false, false)
		cli2 := newClient(t, rig2, SourceCNB, 2*time.Second)
		offer2, err := cli2.Check(t.Context())
		if err != nil || offer2 == nil {
			t.Fatalf("rig2 Check: %+v, %v", offer2, err)
		}
		rig2.cnbCfg.Store(&mirrorServerBehavior{fullStatus: http.StatusBadGateway})
		rig2.ghCfg.Store(&mirrorServerBehavior{fullStatus: http.StatusGatewayTimeout})
		prep2, err := cli2.Prepare(t.Context(), offer2, nil)
		if prep2 != nil || err == nil || !errors.Is(err, ErrAllSourcesFailed) || !strings.Contains(err.Error(), "cnb") || !strings.Contains(err.Error(), "github") {
			t.Fatalf("both Prepare failed: prep=%+v err=%v", prep2, err)
		}
	})

	t.Run("parent-context-canceled-aborts-without-hitting-fallback", func(t *testing.T) {
		// Cancel during Check.
		rig := newRig(t)
		started := make(chan struct{})
		rig.cnbCfg.Store(&mirrorServerBehavior{blockUntilDone: started})
		cli := newClient(t, rig, SourceCNB, 5*time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			<-started
			cancel()
		}()
		offer, err := cli.Check(ctx)
		if offer != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Check = (%+v, %v)", offer, err)
		}
		if rig.ghHits.total.Load() != 0 {
			t.Fatalf("canceled Check still hit fallback server %d times", rig.ghHits.total.Load())
		}

		// Cancel during Prepare.
		rig2 := newRig(t)
		rig2.buildFeed("0.2.0", false, false)
		cli2 := newClient(t, rig2, SourceCNB, 5*time.Second)
		offer2, err := cli2.Check(t.Context())
		if err != nil || offer2 == nil {
			t.Fatalf("rig2 Check: %+v, %v", offer2, err)
		}
		ghBefore := rig2.ghHits.total.Load()
		dlStarted := make(chan struct{})
		rig2.cnbCfg.Store(&mirrorServerBehavior{blockUntilDone: dlStarted})
		dlCtx, dlCancel := context.WithCancel(t.Context())
		go func() {
			<-dlStarted
			dlCancel()
		}()
		prep2, err := cli2.Prepare(dlCtx, offer2, nil)
		if prep2 != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Prepare = (%+v, %v)", prep2, err)
		}
		if rig2.ghHits.total.Load() != ghBefore {
			t.Fatalf("canceled Prepare still hit fallback server %d times", rig2.ghHits.total.Load()-ghBefore)
		}
	})

	t.Run("tampered-bytes-or-signature-on-fallback-rejected", func(t *testing.T) {
		// Tampered Ed25519 signature on fallback Check.
		rigSig := newRig(t)
		rigSig.cnbCfg.Store(&mirrorServerBehavior{feedStatus: http.StatusBadGateway})
		rigSig.ghCfg.Store(&mirrorServerBehavior{sigTamper: true})
		cliSig := newClient(t, rigSig, SourceCNB, 2*time.Second)
		if offer, err := cliSig.Check(t.Context()); offer != nil || !errors.Is(err, update.ErrSignature) {
			t.Fatalf("tampered fallback signature = (%+v, %v), want ErrSignature", offer, err)
		}

		// Tampered SHA-256 bytes on fallback Prepare (both delta patch and full package).
		rigSum := newRig(t)
		cliSum := newClient(t, rigSum, SourceCNB, 2*time.Second)
		offer, err := cliSum.Check(t.Context())
		if err != nil || offer == nil {
			t.Fatalf("Check before tampered Prepare: %+v, %v", offer, err)
		}
		rigSum.cnbCfg.Store(&mirrorServerBehavior{
			patchStatus: http.StatusBadGateway,
			fullStatus:  http.StatusBadGateway,
		})
		rigSum.ghCfg.Store(&mirrorServerBehavior{
			patchTamper: true,
			fullTamper:  true,
		})
		prep, err := cliSum.Prepare(t.Context(), offer, nil)
		if prep != nil || !errors.Is(err, update.ErrChecksum) {
			t.Fatalf("tampered fallback bytes = (%+v, %v), want update.ErrChecksum", prep, err)
		}
	})
}
