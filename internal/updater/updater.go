package updater

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/update"
	"markstack/internal/buildinfo"
	"markstack/internal/sysproxy"
)

const (
	SourceGitHub = "github"
	SourceCNB    = "cnb"

	githubReleaseBase     = "https://github.com/caichangqing1120/markstack/releases"
	cnbReleaseBase        = "https://cnb.cool/caichangqing1120/markstack/-/releases"
	defaultAttemptTimeout = 12 * time.Second
)

var (
	ErrNotConfigured    = errors.New("updates are not configured for this build")
	ErrNoRelease        = errors.New("no releases in the selected update channel")
	ErrAllSourcesFailed = errors.New("all update sources failed")
)

func NormalizeSource(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), SourceCNB) {
		return SourceCNB
	}
	return SourceGitHub
}

func oppositeSource(source string) string {
	if NormalizeSource(source) == SourceCNB {
		return SourceGitHub
	}
	return SourceCNB
}

type Config struct {
	Version, Channel, InstalledChannel, FeedURL, PublicKey, Directory string
	Source                                                            string
	MirrorFeedURL                                                     string
	AttemptTimeout                                                    time.Duration
	HTTP                                                              *http.Client
}

type updateEndpoint struct {
	source      string
	feedURL     string
	releaseBase string
	viva        *update.Client
}

type Client struct {
	mu             sync.RWMutex
	source         string
	endpoints      []updateEndpoint
	httpClient     *http.Client
	version        string
	channel        string
	directory      string
	executable     string
	install        func(update.InstallOptions, func()) error
	allowDelta     bool
	attemptTimeout time.Duration
}

type Offer struct {
	Version          string
	FullSize         int64
	PatchSize        int64
	Notes            string
	NotesURL         string
	SourceUsed       string
	FallbackUsed     bool
	owner            *Client
	version          string
	full, patchAsset update.Asset
	patch            update.Patch
}

type Progress struct {
	Done, Total int64
	Delta       bool
	Applying    bool
	Source      string
	Fallback    bool
}

type Prepared struct {
	SourceUsed   string
	FallbackUsed bool
	owner        *Client
	options      update.InstallOptions
	staging      string
}

func (prepared *Prepared) Close() {
	if prepared != nil && prepared.staging != "" {
		_ = os.RemoveAll(prepared.staging)
		prepared.staging = ""
		prepared.options.Payload = ""
	}
}

func New(config Config) (*Client, error) {
	feedURL := strings.TrimSpace(config.FeedURL)
	if config.PublicKey == "" || feedURL == "" {
		return nil, ErrNotConfigured
	}
	key, err := update.ParsePublicKey(config.PublicKey)
	if err != nil {
		return nil, err
	}
	installedChannel := config.InstalledChannel
	if installedChannel == "" {
		installedChannel = config.Channel
	}
	allowDelta := installedChannel == config.Channel
	current := config.Version
	if !allowDelta {
		current = "0.0.0"
	}
	httpClient := config.HTTP
	if httpClient == nil {
		httpClient = sysproxy.NewHTTPClient(0)
	}
	newVivaClient := func(targetFeedURL string) (*update.Client, error) {
		return update.New(update.Config{
			Current: current, App: buildinfo.AppID, Channel: config.Channel,
			FeedURL: targetFeedURL, PublicKeys: []ed25519.PublicKey{key}, HTTP: httpClient,
		})
	}
	primaryViva, err := newVivaClient(feedURL)
	if err != nil {
		return nil, err
	}
	if config.Directory == "" {
		return nil, errors.New("missing update directory")
	}
	directory, err := filepath.Abs(config.Directory)
	if err != nil {
		return nil, err
	}

	preferredSource := NormalizeSource(config.Source)
	mirrorURL := strings.TrimSpace(config.MirrorFeedURL)
	if mirrorURL == "" {
		mirrorURL = deriveOfficialMirrorFeedURL(feedURL)
	}
	if mirrorURL == feedURL {
		mirrorURL = ""
	}

	var endpoints []updateEndpoint
	if mirrorURL == "" {
		epSource := preferredSource
		if detected, ok := detectEndpointSource(feedURL); ok {
			epSource = detected
		}
		endpoints = []updateEndpoint{{
			source:      epSource,
			feedURL:     feedURL,
			releaseBase: deriveReleaseBase(feedURL),
			viva:        primaryViva,
		}}
	} else {
		mirrorViva, err := newVivaClient(mirrorURL)
		if err != nil {
			return nil, err
		}
		firstSource, secondSource := classifyEndpointPair(feedURL, mirrorURL, preferredSource)
		endpoints = []updateEndpoint{
			{
				source:      firstSource,
				feedURL:     feedURL,
				releaseBase: deriveReleaseBase(feedURL),
				viva:        primaryViva,
			},
			{
				source:      secondSource,
				feedURL:     mirrorURL,
				releaseBase: deriveReleaseBase(mirrorURL),
				viva:        mirrorViva,
			},
		}
	}

	attemptTimeout := config.AttemptTimeout
	if attemptTimeout <= 0 {
		attemptTimeout = defaultAttemptTimeout
	}

	return &Client{
		source:         preferredSource,
		endpoints:      endpoints,
		httpClient:     httpClient,
		version:        config.Version,
		channel:        config.Channel,
		directory:      directory,
		install:        update.Install,
		allowDelta:     allowDelta,
		attemptTimeout: attemptTimeout,
	}, nil
}

func (client *Client) SetSource(source string) {
	if client == nil {
		return
	}
	normalized := NormalizeSource(source)
	client.mu.Lock()
	client.source = normalized
	client.mu.Unlock()
}

func (client *Client) Source() string {
	if client == nil {
		return SourceGitHub
	}
	client.mu.RLock()
	defer client.mu.RUnlock()
	if client.source == "" {
		return SourceGitHub
	}
	return client.source
}

func (client *Client) orderedEndpoints() []updateEndpoint {
	preferred := client.Source()
	if len(client.endpoints) == 0 {
		return nil
	}
	if len(client.endpoints) == 1 {
		only := client.endpoints[0]
		if _, explicit := detectEndpointSource(only.feedURL); !explicit {
			only.source = preferred
		}
		return []updateEndpoint{only}
	}
	first, second := client.endpoints[0], client.endpoints[1]
	if second.source == preferred && first.source != preferred {
		return []updateEndpoint{second, first}
	}
	return []updateEndpoint{first, second}
}

func (client *Client) Check(ctx context.Context) (*Offer, error) {
	endpoints := client.orderedEndpoints()
	if len(endpoints) == 0 {
		return nil, ErrNotConfigured
	}
	primary := endpoints[0]
	var secondary *updateEndpoint
	if len(endpoints) > 1 {
		secondary = &endpoints[1]
	}

	offer, err1 := client.checkEndpoint(ctx, primary, secondary, false)
	if err1 == nil {
		return offer, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if secondary == nil {
		return nil, err1
	}

	offer, err2 := client.checkEndpoint(ctx, *secondary, &primary, true)
	if err2 == nil {
		return offer, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, combineSourceErrors(primary.source, err1, secondary.source, err2)
}

func (client *Client) checkEndpoint(parentCtx context.Context, ep updateEndpoint, fallback *updateEndpoint, isFallback bool) (*Offer, error) {
	timeout := client.attemptTimeout
	if timeout <= 0 {
		timeout = defaultAttemptTimeout
	}
	attemptCtx, cancel := context.WithTimeout(parentCtx, timeout)
	feed, err := ep.viva.Check(attemptCtx)
	attemptTimedOut := parentCtx.Err() == nil && errors.Is(attemptCtx.Err(), context.DeadlineExceeded)
	cancel()
	if err != nil {
		if err.Error() == "update: "+ep.feedURL+": 404 Not Found" {
			return nil, ErrNoRelease
		}
		if attemptTimedOut && !errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s check timed out: %w (%v)", ep.source, context.DeadlineExceeded, err)
		}
		return nil, err
	}
	if feed == nil {
		return nil, nil
	}
	if !client.allowDelta {
		order, err := update.Compare(feed.Latest.Version, client.version)
		if err != nil || order < 0 {
			return nil, err
		}
	}
	full, err := feed.Asset(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" && full.Format != update.FormatNSIS {
		return nil, fmt.Errorf("%w: missing Windows installer", update.ErrNoAsset)
	}
	offer := &Offer{
		Version:      feed.Latest.Version,
		FullSize:     full.Size,
		SourceUsed:   ep.source,
		FallbackUsed: isFallback,
		owner:        client,
		version:      feed.Latest.Version,
		full:         full,
	}
	var secondaryBase string
	if fallback != nil {
		secondaryBase = fallback.releaseBase
	}
	offer.Notes, offer.NotesURL = client.fetchReleaseNotes(parentCtx, feed.Latest.Version, feed.Latest.NotesURL, ep.releaseBase, secondaryBase)
	if client.allowDelta {
		for _, asset := range feed.Latest.Assets {
			if asset.OS != full.OS || asset.Arch != full.Arch {
				continue
			}
			if patch, ok := asset.PatchFrom(client.version); ok && patch.Size < full.Size && (offer.PatchSize == 0 || patch.Size < offer.PatchSize) {
				offer.patch, offer.patchAsset, offer.PatchSize = patch, asset, patch.Size
			}
		}
	}
	return offer, nil
}

func (client *Client) Prepare(ctx context.Context, offer *Offer, progress func(Progress)) (*Prepared, error) {
	if offer == nil || offer.owner != client {
		return nil, errors.New("no verified update selected")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoints := client.orderedEndpoints()
	if len(endpoints) == 0 {
		return nil, ErrNotConfigured
	}
	primary := endpoints[0]
	hasSecondary := len(endpoints) > 1
	var secondary updateEndpoint
	if hasSecondary {
		secondary = endpoints[1]
	}

	if err := privateDirectory(filepath.Dir(client.directory)); err != nil {
		return nil, err
	}
	if err := privateDirectory(client.directory); err != nil {
		return nil, err
	}
	cache := filepath.Join(client.directory, offer.full.SHA256)
	if err := privateDirectory(cache); err != nil {
		return nil, err
	}
	report := func(value Progress) {
		if progress != nil {
			progress(value)
		}
	}
	name := "markstack"
	switch runtime.GOOS {
	case "darwin":
		name = buildinfo.AppID
	case "windows":
		name = "markstack.exe"
	}
	options := update.InstallOptions{Asset: offer.full, Version: offer.version, App: name, Args: os.Args[1:]}

	// Step A: Delta patch with bidirectional source fallback.
	if offer.patch.FromVersion != "" {
		patchAsset, patchItem, _ := resolvePatchForAttempt(offer.patchAsset, offer.patch, primary, false, "")
		patchPath, patchErr := client.downloadPatchAttempt(ctx, primary, patchAsset, patchItem, cache, func(done, total int64) {
			report(Progress{Done: done, Total: total, Delta: true, Source: primary.source, Fallback: false})
		})
		usedSource := primary.source
		usedFallback := false
		usedAsset := patchAsset
		if patchErr != nil && ctx.Err() == nil && hasSecondary {
			if secAsset, secPatch, ok := resolvePatchForAttempt(offer.patchAsset, offer.patch, secondary, true, patchItem.URL); ok {
				patchPath, patchErr = client.downloadPatchAttempt(ctx, secondary, secAsset, secPatch, cache, func(done, total int64) {
					report(Progress{Done: done, Total: total, Delta: true, Source: secondary.source, Fallback: true})
				})
				if patchErr == nil {
					usedSource = secondary.source
					usedFallback = true
					usedAsset = secAsset
				}
			}
		}
		if patchErr == nil && ctx.Err() == nil {
			report(Progress{Done: offer.patch.Size, Total: offer.patch.Size, Delta: true, Applying: true, Source: usedSource, Fallback: usedFallback})
			payload, staging, applyErr := client.applyPatch(ctx, patchPath, offer.version, cache)
			if applyErr == nil {
				options.Payload, options.Asset = payload, usedAsset
				return &Prepared{
					SourceUsed:   usedSource,
					FallbackUsed: usedFallback,
					owner:        client,
					options:      options,
					staging:      staging,
				}, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Step B: Full package download with bidirectional source fallback.
	primaryFull, _ := resolveAssetForAttempt(offer.full, primary, false, "")
	artifact, err1 := client.downloadFullAttempt(ctx, primary, primaryFull, cache, func(done, total int64) {
		report(Progress{Done: done, Total: total, Source: primary.source, Fallback: false})
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err1 == nil {
		options.Artifact = artifact
		options.Asset = primaryFull
		return &Prepared{
			SourceUsed:   primary.source,
			FallbackUsed: false,
			owner:        client,
			options:      options,
		}, nil
	}
	if !hasSecondary {
		return nil, err1
	}
	secondaryFull, ok := resolveAssetForAttempt(offer.full, secondary, true, primaryFull.URL)
	if !ok {
		return nil, err1
	}
	artifact, err2 := client.downloadFullAttempt(ctx, secondary, secondaryFull, cache, func(done, total int64) {
		report(Progress{Done: done, Total: total, Source: secondary.source, Fallback: true})
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err2 != nil {
		return nil, combineSourceErrors(primary.source, err1, secondary.source, err2)
	}
	options.Artifact = artifact
	options.Asset = secondaryFull
	return &Prepared{
		SourceUsed:   secondary.source,
		FallbackUsed: true,
		owner:        client,
		options:      options,
	}, nil
}

func (client *Client) downloadPatchAttempt(parentCtx context.Context, ep updateEndpoint, asset update.Asset, patch update.Patch, cache string, progress func(done, total int64)) (string, error) {
	return client.runWithInactivityTimeout(parentCtx, ep.source, progress, func(attemptCtx context.Context, trackedProgress func(done, total int64)) (string, error) {
		return ep.viva.DownloadPatch(attemptCtx, asset, patch, cache, trackedProgress)
	})
}

func (client *Client) downloadFullAttempt(parentCtx context.Context, ep updateEndpoint, asset update.Asset, cache string, progress func(done, total int64)) (string, error) {
	return client.runWithInactivityTimeout(parentCtx, ep.source, progress, func(attemptCtx context.Context, trackedProgress func(done, total int64)) (string, error) {
		return ep.viva.Download(attemptCtx, asset, cache, trackedProgress)
	})
}

func (client *Client) runWithInactivityTimeout(parentCtx context.Context, source string, progress func(done, total int64), fn func(context.Context, func(int64, int64)) (string, error)) (string, error) {
	timeout := client.attemptTimeout
	if timeout <= 0 {
		timeout = defaultAttemptTimeout
	}
	attemptCtx, cancelAttempt := context.WithCancelCause(parentCtx)
	defer cancelAttempt(nil)

	var timerMu sync.Mutex
	watchdog := time.AfterFunc(timeout, func() {
		cancelAttempt(context.DeadlineExceeded)
	})
	defer func() {
		timerMu.Lock()
		watchdog.Stop()
		timerMu.Unlock()
	}()

	var lastDone int64 = -1
	tracked := func(done, total int64) {
		if done > lastDone {
			lastDone = done
			timerMu.Lock()
			watchdog.Reset(timeout)
			timerMu.Unlock()
		}
		if progress != nil {
			progress(done, total)
		}
	}

	path, err := fn(attemptCtx, tracked)
	if err != nil && parentCtx.Err() == nil && errors.Is(context.Cause(attemptCtx), context.DeadlineExceeded) {
		return "", fmt.Errorf("%s download timed out after %s: %w (%v)", source, timeout, context.DeadlineExceeded, err)
	}
	return path, err
}

func (client *Client) Install(prepared *Prepared, quitFunc func()) error {
	if prepared == nil || prepared.owner != client {
		return errors.New("no prepared update to install")
	}
	if err := prepareStagedMacOSPayload(prepared.options.Payload); err != nil {
		return err
	}
	return client.install(prepared.options, quitFunc)
}

func combineSourceErrors(primarySource string, err1 error, secondarySource string, err2 error) error {
	noRel1 := errors.Is(err1, ErrNoRelease)
	noRel2 := errors.Is(err2, ErrNoRelease)
	switch {
	case noRel1 && noRel2:
		return ErrNoRelease
	case noRel1:
		return fmt.Errorf("%w (%s: %v; %s: %w)", ErrAllSourcesFailed, primarySource, err1, secondarySource, err2)
	case noRel2:
		return fmt.Errorf("%w (%s: %w; %s: %v)", ErrAllSourcesFailed, primarySource, err1, secondarySource, err2)
	default:
		return fmt.Errorf("%w (%s: %w; %s: %w)", ErrAllSourcesFailed, primarySource, err1, secondarySource, err2)
	}
}

func detectEndpointSource(rawFeedURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawFeedURL))
	if err != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "cnb.cool" || strings.Contains(u.Path, "/-/releases/"):
		return SourceCNB, true
	case host == "github.com":
		return SourceGitHub, true
	default:
		return "", false
	}
}

func classifyEndpointPair(firstFeedURL, secondFeedURL, preferredSource string) (string, string) {
	s1, ok1 := detectEndpointSource(firstFeedURL)
	s2, ok2 := detectEndpointSource(secondFeedURL)
	switch {
	case ok1 && ok2 && s1 != s2:
		return s1, s2
	case ok1:
		return s1, oppositeSource(s1)
	case ok2:
		return oppositeSource(s2), s2
	default:
		primary := NormalizeSource(preferredSource)
		return primary, oppositeSource(primary)
	}
}

func deriveOfficialMirrorFeedURL(rawFeedURL string) string {
	trimmed := strings.TrimSpace(rawFeedURL)
	u, err := parseStrictHTTPSURL(trimmed)
	if err != nil {
		return ""
	}
	switch {
	case strings.EqualFold(u.Host, "github.com"):
		if suffix, ok := strings.CutPrefix(u.Path, "/caichangqing1120/markstack/releases/"); ok && validReleaseFeedSuffix(suffix) {
			return cnbReleaseBase + "/" + suffix
		}
	case strings.EqualFold(u.Host, "cnb.cool"):
		if suffix, ok := strings.CutPrefix(u.Path, "/caichangqing1120/markstack/-/releases/"); ok && validReleaseFeedSuffix(suffix) {
			return githubReleaseBase + "/" + suffix
		}
	}
	return ""
}

func validReleaseFeedSuffix(suffix string) bool {
	if suffix == "latest/download/latest.json" {
		return true
	}
	if tag, ok := strings.CutPrefix(suffix, "download/"); ok {
		if tag, ok = strings.CutSuffix(tag, "/latest.json"); ok {
			return isSafeReleaseSegment(tag)
		}
	}
	return false
}

func deriveReleaseBase(rawFeedURL string) string {
	trimmed := strings.TrimSpace(rawFeedURL)
	if _, err := parseStrictHTTPSURL(trimmed); err != nil {
		return ""
	}
	var candidate string
	switch {
	case strings.HasSuffix(trimmed, "/latest/download/latest.json"):
		candidate = strings.TrimSuffix(trimmed, "/latest/download/latest.json")
	case strings.HasSuffix(trimmed, "/download/beta/latest.json"):
		candidate = strings.TrimSuffix(trimmed, "/download/beta/latest.json")
	default:
		const marker = "/releases/download/"
		if idx := strings.LastIndex(trimmed, marker); idx >= 0 && strings.HasSuffix(trimmed, "/latest.json") {
			tag := strings.TrimSuffix(trimmed[idx+len(marker):], "/latest.json")
			if isSafeReleaseSegment(tag) {
				candidate = trimmed[:idx+len("/releases")]
			}
		}
	}
	if candidate == "" {
		return ""
	}
	baseURL, err := parseStrictHTTPSURL(candidate)
	if err != nil || !strings.HasSuffix(baseURL.Path, "/releases") {
		return ""
	}
	return candidate
}

func rewriteReleaseDownloadURL(rawURL, targetReleaseBase string) (string, bool) {
	if strings.TrimSpace(targetReleaseBase) == "" {
		return "", false
	}
	baseURL, err := parseStrictHTTPSURL(strings.TrimSpace(targetReleaseBase))
	if err != nil {
		return "", false
	}
	basePath := strings.TrimSuffix(baseURL.Path, "/")
	if !strings.HasSuffix(basePath, "/releases") {
		return "", false
	}

	srcURL, err := parseStrictHTTPSURL(strings.TrimSpace(rawURL))
	if err != nil {
		return "", false
	}
	escapedPath := srcURL.EscapedPath()
	const marker = "/releases/download/"
	idx := strings.Index(escapedPath, marker)
	if idx < 0 {
		return "", false
	}
	rest := escapedPath[idx+len(marker):]
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		return "", false
	}
	tag, err1 := url.PathUnescape(parts[0])
	filename, err2 := url.PathUnescape(parts[1])
	if err1 != nil || err2 != nil || !isSafeReleaseSegment(tag) || !isSafeReleaseSegment(filename) {
		return "", false
	}

	out := *baseURL
	out.Path = basePath + "/download/" + tag + "/" + filename
	out.RawPath = ""
	return out.String(), true
}

func parseStrictHTTPSURL(raw string) (*url.URL, error) {
	if raw == "" || strings.Contains(raw, "\\") {
		return nil, errors.New("invalid url")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid https url")
	}
	lowerEscaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(lowerEscaped, "%2f") || strings.Contains(lowerEscaped, "%5c") || strings.Contains(lowerEscaped, "%00") {
		return nil, errors.New("encoded path separator")
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == ".." || seg == "." {
			return nil, errors.New("dot path segment")
		}
	}
	return u, nil
}

func isSafeReleaseSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "..") {
		return false
	}
	for _, r := range seg {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func rewriteAssetForEndpoint(asset update.Asset, releaseBase string) (update.Asset, bool) {
	if releaseBase == "" {
		return asset, false
	}
	rewrittenURL, ok := rewriteReleaseDownloadURL(asset.URL, releaseBase)
	if !ok {
		return asset, false
	}
	cloned := asset
	cloned.URL = rewrittenURL
	if len(asset.Patches) > 0 {
		cloned.Patches = make([]update.Patch, len(asset.Patches))
		for i, p := range asset.Patches {
			if pURL, pOK := rewriteReleaseDownloadURL(p.URL, releaseBase); pOK {
				p.URL = pURL
			}
			cloned.Patches[i] = p
		}
	}
	return cloned, true
}

func rewritePatchForEndpoint(patch update.Patch, releaseBase string) (update.Patch, bool) {
	if releaseBase == "" {
		return patch, false
	}
	rewrittenURL, ok := rewriteReleaseDownloadURL(patch.URL, releaseBase)
	if !ok {
		return patch, false
	}
	cloned := patch
	cloned.URL = rewrittenURL
	return cloned, true
}

func resolveAssetForAttempt(asset update.Asset, ep updateEndpoint, isSecondary bool, primaryURL string) (update.Asset, bool) {
	if rewritten, ok := rewriteAssetForEndpoint(asset, ep.releaseBase); ok {
		if isSecondary && rewritten.URL == primaryURL {
			return asset, false
		}
		return rewritten, true
	}
	if !isSecondary {
		return asset, true
	}
	return asset, false
}

func resolvePatchForAttempt(patchAsset update.Asset, patch update.Patch, ep updateEndpoint, isSecondary bool, primaryPatchURL string) (update.Asset, update.Patch, bool) {
	rewrittenPatch, ok := rewritePatchForEndpoint(patch, ep.releaseBase)
	if ok {
		if isSecondary && rewrittenPatch.URL == primaryPatchURL {
			return patchAsset, patch, false
		}
		rewrittenAsset := patchAsset
		if a, assetOK := rewriteAssetForEndpoint(patchAsset, ep.releaseBase); assetOK {
			rewrittenAsset = a
		}
		return rewrittenAsset, rewrittenPatch, true
	}
	if !isSecondary {
		return patchAsset, patch, true
	}
	return patchAsset, patch, false
}

func privateDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("unsafe update directory: %s", path)
	}
	return nil
}
