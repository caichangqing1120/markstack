package syncbackup

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	chunkMagic        = "MSCK01"
	manifestMagic     = "MSMF01"
	manifestKey       = "manifest.msmf"
	maxChunkPlainSize = 64 << 20
	maxManifestSize   = 16 << 20
)

type ManifestEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type EncryptedManifest struct {
	Version    int               `json:"version"`
	DeviceID   string            `json:"deviceId,omitempty"`
	DeviceName string            `json:"deviceName,omitempty"`
	UpdatedAt  string            `json:"updatedAt"`
	Entries    []ManifestEntry   `json:"entries"`
	Tombstones map[string]string `json:"tombstones,omitempty"`
	Devices    []DeviceRecord    `json:"devices,omitempty"`
}

func encryptFramedBlob(magic, passphrase string, plain []byte) ([]byte, error) {
	if passphrase == "" {
		return nil, ErrEmptyPassphrase
	}
	var compBuf bytes.Buffer
	fw, err := flate.NewWriter(&compBuf, flate.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(plain); err != nil {
		_ = fw.Close()
		return nil, err
	}
	if err := fw.Close(); err != nil {
		return nil, err
	}
	compressed := compBuf.Bytes()

	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	// Use fast 25,000 PBKDF2 iterations per individual chunk; manifest uses full 200,000.
	iters := 25_000
	if magic == manifestMagic {
		iters = pbkdf2Iterations
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, iters, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(magic)+saltSize+nonceSize+len(compressed)+gcm.Overhead())
	out = append(out, magic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = append(out, gcm.Seal(nil, nonce, compressed, []byte(magic))...)
	return out, nil
}

func decryptFramedBlob(magic, passphrase string, blob []byte, maxPlain int64) ([]byte, error) {
	if passphrase == "" {
		return nil, ErrEmptyPassphrase
	}
	headerLen := len(magic) + saltSize + nonceSize
	if len(blob) <= headerLen || string(blob[:len(magic)]) != magic {
		return nil, ErrInvalidArchive
	}
	salt := blob[len(magic) : len(magic)+saltSize]
	nonce := blob[len(magic)+saltSize : headerLen]
	ciphertext := blob[headerLen:]
	iters := 25_000
	if magic == manifestMagic {
		iters = pbkdf2Iterations
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, iters, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	compressed, err := gcm.Open(nil, nonce, ciphertext, []byte(magic))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	fr := flate.NewReader(bytes.NewReader(compressed))
	defer fr.Close()
	plain, err := io.ReadAll(io.LimitReader(fr, maxPlain+1))
	if err != nil || int64(len(plain)) > maxPlain {
		return nil, ErrInvalidArchive
	}
	return plain, nil
}

func chunkRelKey(sumHex string) string {
	if len(sumHex) < 4 {
		return "objects/" + sumHex + ".msblk"
	}
	return "objects/" + sumHex[:2] + "/" + sumHex + ".msblk"
}

type objectTransport struct {
	get func(ctx context.Context, key string) ([]byte, error)
	put func(ctx context.Context, key string, data []byte) error
	// legacyPull optionally pulls a v0.4.x single-archive MSBK01 bundle if manifest.msmf does not exist yet.
	legacyPull func(ctx context.Context) ([]byte, error)
}

func usesIncrementalObjectTransport(cfg Config) bool {
	switch cfg.Provider {
	case ProviderS3, ProviderGit:
		return true
	case ProviderWebDAV:
		return strings.HasSuffix(strings.TrimSpace(cfg.WebDAVPath), "/")
	default:
		return false
	}
}

// SyncBidirectional executes a 3-way per-file sync (with incremental content-addressed chunks
// on S3/Git/WebDAV-dir and embedded-manifest single-bundle compatibility on single-file WebDAV).
func SyncBidirectional(
	ctx context.Context,
	cfg Config,
	secrets Secrets,
	gitWorkDir string,
	baseline map[string]string,
	localFiles map[string][]byte,
	now time.Time,
) (MergeResult, error) {
	if secrets.Passphrase == "" {
		return MergeResult{}, ErrEmptyPassphrase
	}
	cfg, _ = EnsureDeviceIdentity(cfg)
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if !usesIncrementalObjectTransport(cfg) {
		return syncSingleBundleWebDAV(ctx, cfg, secrets, baseline, localFiles, now)
	}

	switch cfg.Provider {
	case ProviderS3:
		tr := objectTransport{
			get:        func(c context.Context, key string) ([]byte, error) { return GetS3Object(c, cfg, secrets, key) },
			put:        func(c context.Context, key string, data []byte) error { return PutS3Object(c, cfg, secrets, key, data) },
			legacyPull: func(c context.Context) ([]byte, error) { return PullS3(c, cfg, secrets) },
		}
		return syncViaObjectTransport(ctx, cfg, secrets.Passphrase, tr, baseline, localFiles, now)
	case ProviderWebDAV:
		tr := objectTransport{
			get: func(c context.Context, key string) ([]byte, error) { return GetWebDAVObject(c, cfg, secrets, key) },
			put: func(c context.Context, key string, data []byte) error {
				return PutWebDAVObject(c, cfg, secrets, key, data)
			},
		}
		return syncViaObjectTransport(ctx, cfg, secrets.Passphrase, tr, baseline, localFiles, now)
	case ProviderGit:
		return syncIncrementalGit(ctx, cfg, secrets, gitWorkDir, baseline, localFiles, now)
	default:
		return MergeResult{}, errors.New("unsupported sync provider")
	}
}

// PullRemoteTree fetches and decrypts the full current remote file tree, supporting both
// MSMF01 incremental object vaults and legacy MSBK01 single-file archives.
func PullRemoteTree(ctx context.Context, cfg Config, secrets Secrets, gitWorkDir string) (map[string][]byte, RemoteTreeMeta, error) {
	if secrets.Passphrase == "" {
		return nil, RemoteTreeMeta{}, ErrEmptyPassphrase
	}
	if !usesIncrementalObjectTransport(cfg) {
		blob, err := PullWebDAV(ctx, cfg, secrets)
		if err != nil {
			return nil, RemoteTreeMeta{}, err
		}
		files, meta, err := extractArchiveWithMeta(secrets.Passphrase, blob)
		return files, meta, err
	}
	switch cfg.Provider {
	case ProviderS3:
		tr := objectTransport{
			get:        func(c context.Context, key string) ([]byte, error) { return GetS3Object(c, cfg, secrets, key) },
			legacyPull: func(c context.Context) ([]byte, error) { return PullS3(c, cfg, secrets) },
		}
		return pullFromObjectTransport(ctx, secrets.Passphrase, tr, nil)
	case ProviderWebDAV:
		tr := objectTransport{
			get: func(c context.Context, key string) ([]byte, error) { return GetWebDAVObject(c, cfg, secrets, key) },
		}
		return pullFromObjectTransport(ctx, secrets.Passphrase, tr, nil)
	case ProviderGit:
		repoURL, err := ValidateGitRepo(cfg.GitRepoURL)
		if err != nil {
			return nil, RemoteTreeMeta{}, err
		}
		branch := strings.TrimSpace(cfg.GitBranch)
		if branch == "" {
			branch = "main"
		}
		if err := prepareGitRepo(ctx, repoURL, branch, secrets, gitWorkDir); err != nil {
			return nil, RemoteTreeMeta{}, err
		}
		tr := objectTransport{
			get: func(_ context.Context, key string) ([]byte, error) {
				b, readErr := os.ReadFile(filepath.Join(gitWorkDir, filepath.FromSlash(key)))
				if errors.Is(readErr, os.ErrNotExist) {
					return nil, ErrRemoteNotFound
				}
				return b, readErr
			},
			legacyPull: func(_ context.Context) ([]byte, error) {
				b, readErr := os.ReadFile(filepath.Join(gitWorkDir, "markstack-backup"+BackupExtension))
				if errors.Is(readErr, os.ErrNotExist) {
					return nil, ErrRemoteNotFound
				}
				return b, readErr
			},
		}
		return pullFromObjectTransport(ctx, secrets.Passphrase, tr, nil)
	default:
		return nil, RemoteTreeMeta{}, errors.New("unsupported sync provider")
	}
}

func pullFromObjectTransport(ctx context.Context, passphrase string, tr objectTransport, localByHash map[string][]byte) (map[string][]byte, RemoteTreeMeta, error) {
	mfBlob, err := tr.get(ctx, manifestKey)
	if err != nil {
		if errors.Is(err, ErrRemoteNotFound) && tr.legacyPull != nil {
			legacyBlob, legErr := tr.legacyPull(ctx)
			if legErr != nil {
				return nil, RemoteTreeMeta{}, legErr
			}
			return extractArchiveWithMeta(passphrase, legacyBlob)
		}
		return nil, RemoteTreeMeta{}, err
	}
	mfPlain, err := decryptFramedBlob(manifestMagic, passphrase, mfBlob, maxManifestSize)
	if err != nil {
		return nil, RemoteTreeMeta{}, err
	}
	var mf EncryptedManifest
	if err := json.Unmarshal(mfPlain, &mf); err != nil {
		return nil, RemoteTreeMeta{}, ErrInvalidArchive
	}
	files := make(map[string][]byte, len(mf.Entries))
	for _, entry := range mf.Entries {
		if !validArchiveName(entry.Path) || entry.Path == embeddedMetaArchivePath {
			return nil, RemoteTreeMeta{}, ErrUnsafeArchivePath
		}
		if localData, ok := localByHash[entry.SHA256]; ok {
			files[entry.Path] = localData
			continue
		}
		chunkBlob, getErr := tr.get(ctx, chunkRelKey(entry.SHA256))
		if getErr != nil {
			return nil, RemoteTreeMeta{}, fmt.Errorf("fetch chunk %s: %w", entry.Path, getErr)
		}
		plain, decErr := decryptFramedBlob(chunkMagic, passphrase, chunkBlob, maxChunkPlainSize)
		if decErr != nil {
			return nil, RemoteTreeMeta{}, decErr
		}
		if ContentHash(plain) != entry.SHA256 {
			return nil, RemoteTreeMeta{}, ErrInvalidArchive
		}
		files[entry.Path] = plain
	}
	meta := RemoteTreeMeta{
		DeviceID:   mf.DeviceID,
		DeviceName: mf.DeviceName,
		UpdatedAt:  mf.UpdatedAt,
		Tombstones: mf.Tombstones,
		Devices:    mf.Devices,
	}
	return files, meta, nil
}

func syncViaObjectTransport(
	ctx context.Context,
	cfg Config,
	passphrase string,
	tr objectTransport,
	baseline map[string]string,
	localFiles map[string][]byte,
	now time.Time,
) (MergeResult, error) {
	localByHash := make(map[string][]byte, len(localFiles))
	for _, data := range localFiles {
		localByHash[ContentHash(data)] = data
	}

	var remoteHashes map[string]bool
	mfBlob, err := tr.get(ctx, manifestKey)
	var remoteFiles map[string][]byte
	var remoteMeta RemoteTreeMeta
	remoteExists := false

	if err == nil {
		remoteExists = true
		mfPlain, decErr := decryptFramedBlob(manifestMagic, passphrase, mfBlob, maxManifestSize)
		if decErr != nil {
			return MergeResult{}, decErr
		}
		var mf EncryptedManifest
		if json.Unmarshal(mfPlain, &mf) != nil {
			return MergeResult{}, ErrInvalidArchive
		}
		remoteHashes = make(map[string]bool, len(mf.Entries))
		remoteFiles = make(map[string][]byte, len(mf.Entries))
		for _, entry := range mf.Entries {
			if !validArchiveName(entry.Path) || entry.Path == embeddedMetaArchivePath {
				return MergeResult{}, ErrUnsafeArchivePath
			}
			remoteHashes[entry.SHA256] = true
			if localData, ok := localByHash[entry.SHA256]; ok {
				// Fast deduplication: identical SHA-256 already on disk — zero network download!
				remoteFiles[entry.Path] = localData
				continue
			}
			chunkBlob, getErr := tr.get(ctx, chunkRelKey(entry.SHA256))
			if getErr != nil {
				return MergeResult{}, getErr
			}
			plain, cErr := decryptFramedBlob(chunkMagic, passphrase, chunkBlob, maxChunkPlainSize)
			if cErr != nil {
				return MergeResult{}, cErr
			}
			if ContentHash(plain) != entry.SHA256 {
				return MergeResult{}, ErrInvalidArchive
			}
			remoteFiles[entry.Path] = plain
		}
		remoteMeta = RemoteTreeMeta{
			DeviceID:   mf.DeviceID,
			DeviceName: mf.DeviceName,
			UpdatedAt:  mf.UpdatedAt,
			Tombstones: mf.Tombstones,
			Devices:    mf.Devices,
		}
	} else if errors.Is(err, ErrRemoteNotFound) && tr.legacyPull != nil {
		if legBlob, legErr := tr.legacyPull(ctx); legErr == nil {
			legFiles, legMeta, exErr := extractArchiveWithMeta(passphrase, legBlob)
			if exErr != nil {
				return MergeResult{}, exErr
			}
			remoteFiles, remoteMeta, remoteExists = legFiles, legMeta, true
		} else if !errors.Is(legErr, ErrRemoteNotFound) {
			return MergeResult{}, legErr
		}
	} else if !errors.Is(err, ErrRemoteNotFound) {
		return MergeResult{}, err
	}

	merged := mergeEnabledScopes(cfg, baseline, localFiles, remoteFiles, remoteExists, remoteMeta, now)
	if !merged.NeedPush && remoteHashes != nil {
		return merged, nil
	}

	if err := pushManifestAndMissingChunks(ctx, cfg, passphrase, tr.put, remoteHashes, merged, now); err != nil {
		return MergeResult{}, err
	}
	return merged, nil
}

func pushManifestAndMissingChunks(
	ctx context.Context,
	cfg Config,
	passphrase string,
	put func(ctx context.Context, key string, data []byte) error,
	remoteHashes map[string]bool,
	merged MergeResult,
	now time.Time,
) error {
	names := make([]string, 0, len(merged.MergedRemote))
	for name := range merged.MergedRemote {
		if name != embeddedMetaArchivePath {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	uploadedChunk := make(map[string]bool)
	entries := make([]ManifestEntry, 0, len(names))
	for _, name := range names {
		data := merged.MergedRemote[name]
		sum := ContentHash(data)
		entries = append(entries, ManifestEntry{Path: name, SHA256: sum, Size: len(data)})
		if (remoteHashes == nil || !remoteHashes[sum]) && !uploadedChunk[sum] {
			enc, err := encryptFramedBlob(chunkMagic, passphrase, data)
			if err != nil {
				return err
			}
			if err := put(ctx, chunkRelKey(sum), enc); err != nil {
				return err
			}
			uploadedChunk[sum] = true
		}
	}

	mf := EncryptedManifest{
		Version:    1,
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		UpdatedAt:  now.UTC().Format(time.RFC3339),
		Entries:    entries,
		Tombstones: merged.Tombstones,
		Devices:    merged.Devices,
	}
	mfJSON, err := json.Marshal(mf)
	if err != nil {
		return err
	}
	mfEnc, err := encryptFramedBlob(manifestMagic, passphrase, mfJSON)
	if err != nil {
		return err
	}
	return put(ctx, manifestKey, mfEnc)
}

func syncIncrementalGit(
	ctx context.Context,
	cfg Config,
	secrets Secrets,
	workDir string,
	baseline map[string]string,
	localFiles map[string][]byte,
	now time.Time,
) (MergeResult, error) {
	repoURL, err := ValidateGitRepo(cfg.GitRepoURL)
	if err != nil {
		return MergeResult{}, err
	}
	branch := strings.TrimSpace(cfg.GitBranch)
	if branch == "" {
		branch = "main"
	}
	if err := prepareGitRepo(ctx, repoURL, branch, secrets, workDir); err != nil {
		return MergeResult{}, err
	}

	var stagedPaths []string
	tr := objectTransport{
		get: func(_ context.Context, key string) ([]byte, error) {
			b, readErr := os.ReadFile(filepath.Join(workDir, filepath.FromSlash(key)))
			if errors.Is(readErr, os.ErrNotExist) {
				return nil, ErrRemoteNotFound
			}
			return b, readErr
		},
		put: func(_ context.Context, key string, data []byte) error {
			full := filepath.Join(workDir, filepath.FromSlash(key))
			if mkErr := os.MkdirAll(filepath.Dir(full), 0700); mkErr != nil {
				return mkErr
			}
			if wErr := os.WriteFile(full, data, 0600); wErr != nil {
				return wErr
			}
			stagedPaths = append(stagedPaths, key)
			return nil
		},
		legacyPull: func(_ context.Context) ([]byte, error) {
			b, readErr := os.ReadFile(filepath.Join(workDir, "markstack-backup"+BackupExtension))
			if errors.Is(readErr, os.ErrNotExist) {
				return nil, ErrRemoteNotFound
			}
			return b, readErr
		},
	}

	merged, err := syncViaObjectTransport(ctx, cfg, secrets.Passphrase, tr, baseline, localFiles, now)
	if err != nil {
		return MergeResult{}, err
	}
	if len(stagedPaths) != 0 {
		if _, err := runGit(ctx, workDir, secrets, "config", "user.name", "MarkStack Sync"); err != nil {
			return MergeResult{}, err
		}
		if _, err := runGit(ctx, workDir, secrets, "config", "user.email", "sync@markstack.local"); err != nil {
			return MergeResult{}, err
		}
		addArgs := append([]string{"add", "--"}, stagedPaths...)
		if _, err := runGit(ctx, workDir, secrets, addArgs...); err != nil {
			return MergeResult{}, err
		}
		status, err := runGit(ctx, workDir, secrets, "status", "--porcelain")
		if err != nil {
			return MergeResult{}, err
		}
		if strings.TrimSpace(status) != "" {
			if _, err := runGit(ctx, workDir, secrets, "commit", "-m", "chore: incremental encrypted markstack sync"); err != nil {
				return MergeResult{}, err
			}
		}
	}
	// A failed push can leave unpublished commits in an otherwise unchanged cache.
	if _, err := runGit(ctx, workDir, secrets, "push", "-u", "origin", "HEAD:"+branch); err != nil {
		return MergeResult{}, err
	}
	return merged, nil
}

func syncSingleBundleWebDAV(
	ctx context.Context,
	cfg Config,
	secrets Secrets,
	baseline map[string]string,
	localFiles map[string][]byte,
	now time.Time,
) (MergeResult, error) {
	var remoteFiles map[string][]byte
	var remoteMeta RemoteTreeMeta
	remoteExists := false

	blob, pullErr := PullWebDAV(ctx, cfg, secrets)
	if pullErr == nil {
		files, meta, exErr := extractArchiveWithMeta(secrets.Passphrase, blob)
		if exErr != nil {
			return MergeResult{}, exErr
		}
		remoteFiles, remoteMeta, remoteExists = files, meta, true
	} else if !errors.Is(pullErr, ErrRemoteNotFound) {
		return MergeResult{}, pullErr
	}

	merged := mergeEnabledScopes(cfg, baseline, localFiles, remoteFiles, remoteExists, remoteMeta, now)

	payload := make(map[string][]byte, len(merged.MergedRemote)+1)
	for k, v := range merged.MergedRemote {
		payload[k] = v
	}
	metaJSON, err := json.Marshal(RemoteTreeMeta{
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		UpdatedAt:  now.UTC().Format(time.RFC3339),
		Tombstones: merged.Tombstones,
		Devices:    merged.Devices,
	})
	if err == nil {
		payload[embeddedMetaArchivePath] = metaJSON
	}
	outBlob, err := BuildEncryptedArchive(secrets.Passphrase, payload)
	if err != nil {
		return MergeResult{}, err
	}
	if err := PushWebDAV(ctx, cfg, secrets, outBlob); err != nil {
		return MergeResult{}, err
	}
	return merged, nil
}

func extractArchiveWithMeta(passphrase string, blob []byte) (map[string][]byte, RemoteTreeMeta, error) {
	rawFiles, err := ExtractEncryptedArchive(passphrase, blob)
	if err != nil {
		return nil, RemoteTreeMeta{}, err
	}
	var meta RemoteTreeMeta
	if rawMeta, ok := rawFiles[embeddedMetaArchivePath]; ok {
		_ = json.Unmarshal(rawMeta, &meta)
		delete(rawFiles, embeddedMetaArchivePath)
	}
	return rawFiles, meta, nil
}
