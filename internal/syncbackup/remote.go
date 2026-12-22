package syncbackup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const remoteTimeout = 30 * time.Second

// ErrRemoteNotFound indicates the remote sync target has not been initialized yet.
var ErrRemoteNotFound = errors.New("remote sync data not found")

// ValidateEndpoint permits HTTPS remote endpoints and HTTP strictly for local loopback hosts.
func ValidateEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid sync endpoint URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u, nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return u, nil
		}
		return nil, errors.New("sync endpoint requires HTTPS for non-loopback hosts")
	default:
		return nil, errors.New("sync endpoint must use http or https")
	}
}

func webdavTargetURL(cfg Config) (string, error) {
	u, err := ValidateEndpoint(cfg.WebDAVEndpoint)
	if err != nil {
		return "", err
	}
	rel := strings.TrimLeft(strings.TrimSpace(cfg.WebDAVPath), "/")
	if rel == "" {
		rel = "markstack-backup" + BackupExtension
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/") + "/" + rel
	copyURL.RawPath = ""
	return copyURL.String(), nil
}

func PushWebDAV(ctx context.Context, cfg Config, secrets Secrets, blob []byte) error {
	target, err := webdavTargetURL(cfg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(blob))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if cfg.WebDAVUsername != "" || secrets.WebDAVPassword != "" {
		req.SetBasicAuth(cfg.WebDAVUsername, secrets.WebDAVPassword)
	}
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WebDAV upload returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func PullWebDAV(ctx context.Context, cfg Config, secrets Secrets) ([]byte, error) {
	target, err := webdavTargetURL(cfg)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if cfg.WebDAVUsername != "" || secrets.WebDAVPassword != "" {
		req.SetBasicAuth(cfg.WebDAVUsername, secrets.WebDAVPassword)
	}
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrRemoteNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("WebDAV download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxArchiveBlobBytes+1))
}

func s3TargetURL(cfg Config) (*url.URL, error) {
	u, err := ValidateEndpoint(cfg.S3Endpoint)
	if err != nil {
		return nil, err
	}
	bucket := strings.Trim(strings.TrimSpace(cfg.S3Bucket), "/")
	if bucket == "" {
		return nil, errors.New("S3 bucket is required")
	}
	prefix := strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/")
	key := "markstack-backup" + BackupExtension
	if prefix != "" {
		key = prefix + "/" + key
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/") + "/" + bucket + "/" + key
	copyURL.RawPath = s3EscapePath(copyURL.Path)
	return &copyURL, nil
}

func PushS3(ctx context.Context, cfg Config, secrets Secrets, blob []byte) error {
	target, err := s3TargetURL(cfg)
	if err != nil {
		return err
	}
	if cfg.S3AccessKey == "" || secrets.S3SecretKey == "" {
		return errors.New("S3 access key and secret key are required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.String(), bytes.NewReader(blob))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	signS3(req, cfg, secrets.S3SecretKey, ContentHash(blob), time.Now().UTC())
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("S3 upload returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func PullS3(ctx context.Context, cfg Config, secrets Secrets) ([]byte, error) {
	target, err := s3TargetURL(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.S3AccessKey == "" || secrets.S3SecretKey == "" {
		return nil, errors.New("S3 access key and secret key are required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	signS3(req, cfg, secrets.S3SecretKey, ContentHash(nil), time.Now().UTC())
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrRemoteNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("S3 download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxArchiveBlobBytes+1))
}

func signS3(req *http.Request, cfg Config, secretKey, payloadHash string, when time.Time) {
	const algorithm = "AWS4-HMAC-SHA256"
	const signedHeaders = "content-type;host;x-amz-content-sha256;x-amz-date"
	region := strings.TrimSpace(cfg.S3Region)
	if region == "" {
		region = "auto"
	}
	stamp := when.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	contentType := strings.Join(strings.Fields(req.Header.Get("Content-Type")), " ")
	canonical := req.Method + "\n" + req.URL.EscapedPath() + "\n\n" +
		"content-type:" + contentType + "\nhost:" + req.Host + "\nx-amz-content-sha256:" + payloadHash + "\nx-amz-date:" + stamp + "\n\n" +
		signedHeaders + "\n" + payloadHash
	scope := day + "/" + region + "/s3/aws4_request"
	toSign := algorithm + "\n" + stamp + "\n" + scope + "\n" + ContentHash([]byte(canonical))
	key := []byte("AWS4" + secretKey)
	for segment := range strings.SplitSeq(scope, "/") {
		key = hmacSHA256(key, segment)
	}
	signature := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", algorithm+" Credential="+cfg.S3AccessKey+"/"+scope+", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func s3EscapePath(value string) string {
	const hexDigits = "0123456789ABCDEF"
	var escaped strings.Builder
	escaped.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~/", rune(c)) {
			escaped.WriteByte(c)
		} else {
			escaped.WriteByte('%')
			escaped.WriteByte(hexDigits[c>>4])
			escaped.WriteByte(hexDigits[c&15])
		}
	}
	return escaped.String()
}

// ContentHash returns the digest recorded in the synchronization baseline.
func ContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

func ValidateGitRepo(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("Git repository URL is required")
	}
	if _, err := os.Stat(trimmed); err == nil {
		// Allow existing local bare repositories for offline/LAN workflows & tests.
		return filepath.Clean(trimmed), nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("invalid Git repository URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "ssh":
		return trimmed, nil
	case "http":
		h := strings.ToLower(u.Hostname())
		if h == "127.0.0.1" || h == "localhost" || h == "::1" {
			return trimmed, nil
		}
		return "", errors.New("Git HTTP remote must use localhost or HTTPS")
	default:
		return "", errors.New("Git remote must use https://, ssh://, or a local bare repository path")
	}
}

func PushGit(ctx context.Context, cfg Config, secrets Secrets, workDir string, blob []byte) error {
	repoURL, err := ValidateGitRepo(cfg.GitRepoURL)
	if err != nil {
		return err
	}
	branch := strings.TrimSpace(cfg.GitBranch)
	if branch == "" {
		branch = "main"
	}
	if err := prepareGitRepo(ctx, repoURL, branch, secrets, workDir); err != nil {
		return err
	}
	bundlePath := filepath.Join(workDir, "markstack-backup"+BackupExtension)
	if err := os.WriteFile(bundlePath, blob, 0600); err != nil {
		return err
	}
	if _, err := runGit(ctx, workDir, secrets, "config", "user.name", "MarkStack Sync"); err != nil {
		return err
	}
	if _, err := runGit(ctx, workDir, secrets, "config", "user.email", "sync@markstack.local"); err != nil {
		return err
	}
	if _, err := runGit(ctx, workDir, secrets, "add", "markstack-backup"+BackupExtension); err != nil {
		return err
	}
	status, err := runGit(ctx, workDir, secrets, "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		if _, err := runGit(ctx, workDir, secrets, "commit", "-m", "chore: update encrypted markstack backup"); err != nil {
			return err
		}
	}
	_, err = runGit(ctx, workDir, secrets, "push", "-u", "origin", "HEAD:"+branch)
	return err
}

func PullGit(ctx context.Context, cfg Config, secrets Secrets, workDir string) ([]byte, error) {
	repoURL, err := ValidateGitRepo(cfg.GitRepoURL)
	if err != nil {
		return nil, err
	}
	branch := strings.TrimSpace(cfg.GitBranch)
	if branch == "" {
		branch = "main"
	}
	if err := prepareGitRepo(ctx, repoURL, branch, secrets, workDir); err != nil {
		return nil, err
	}
	bundlePath := filepath.Join(workDir, "markstack-backup"+BackupExtension)
	data, err := os.ReadFile(bundlePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrRemoteNotFound
		}
		return nil, err
	}
	return data, nil
}

func prepareGitRepo(ctx context.Context, repoURL, branch string, secrets Secrets, workDir string) error {
	if _, err := os.Stat(filepath.Join(workDir, ".git")); os.IsNotExist(err) {
		if err := os.MkdirAll(workDir, 0700); err != nil {
			return err
		}
		if _, cloneErr := runGit(ctx, "", secrets, "clone", "--branch", branch, "--single-branch", repoURL, workDir); cloneErr != nil {
			// Initialize a cache; the remote check below distinguishes empty repos from failures.
			if _, initErr := runGit(ctx, workDir, secrets, "init", "-b", branch); initErr != nil {
				return cloneErr
			}
			if _, remoteErr := runGit(ctx, workDir, secrets, "remote", "add", "origin", repoURL); remoteErr != nil {
				return remoteErr
			}
		} else {
			return nil
		}
	}
	origin, err := runGit(ctx, workDir, Secrets{}, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	if strings.TrimSpace(origin) != repoURL {
		return errors.New("Git sync cache origin does not match the configured repository")
	}
	pushOrigin, err := runGit(ctx, workDir, Secrets{}, "remote", "get-url", "--push", "origin")
	if err != nil || strings.TrimSpace(pushOrigin) != repoURL {
		return errors.New("Git sync cache push origin does not match the configured repository")
	}
	currentBranch, err := runGit(ctx, workDir, Secrets{}, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(currentBranch) != branch {
		return errors.New("Git sync cache branch does not match the configured branch")
	}
	remoteBranch, err := runGit(ctx, workDir, secrets, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		return err
	}
	if strings.TrimSpace(remoteBranch) == "" {
		return nil
	}
	if _, err := runGit(ctx, workDir, secrets, "fetch", "origin", branch); err != nil {
		return err
	}
	if _, err := runGit(ctx, workDir, secrets, "merge", "--ff-only", "origin/"+branch); err != nil {
		return err
	}
	return nil
}

func runGit(ctx context.Context, dir string, secrets Secrets, args ...string) (string, error) {
	var finalArgs []string
	if secrets.GitToken != "" {
		creds := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + secrets.GitToken))
		finalArgs = append(finalArgs, "-c", "http.extraheader=Authorization: Basic "+creds)
	}
	finalArgs = append(finalArgs, args...)
	cmd := exec.CommandContext(ctx, "git", finalArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", RedactError(fmt.Errorf("git %s: %w (%s)", args[0], err, strings.TrimSpace(string(out))), secrets)
	}
	return string(out), nil
}

// RedactError strips known secret values from error text before displaying in UI or logs.
func RedactError(err error, secrets Secrets) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRemoteNotFound) {
		return ErrRemoteNotFound
	}
	msg := err.Error()
	for _, s := range []string{secrets.Passphrase, secrets.WebDAVPassword, secrets.S3SecretKey, secrets.GitToken} {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[REDACTED]")
		}
	}
	return errors.New(msg)
}

func s3KeyURL(cfg Config, relKey string) (*url.URL, error) {
	u, err := ValidateEndpoint(cfg.S3Endpoint)
	if err != nil {
		return nil, err
	}
	bucket := strings.Trim(strings.TrimSpace(cfg.S3Bucket), "/")
	if bucket == "" {
		return nil, errors.New("S3 bucket is required")
	}
	prefix := strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/")
	key := strings.TrimLeft(relKey, "/")
	if prefix != "" {
		key = prefix + "/" + key
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/") + "/" + bucket + "/" + key
	copyURL.RawPath = s3EscapePath(copyURL.Path)
	return &copyURL, nil
}

func PutS3Object(ctx context.Context, cfg Config, secrets Secrets, relKey string, blob []byte) error {
	target, err := s3KeyURL(cfg, relKey)
	if err != nil {
		return err
	}
	if cfg.S3AccessKey == "" || secrets.S3SecretKey == "" {
		return errors.New("S3 access key and secret key are required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.String(), bytes.NewReader(blob))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	signS3(req, cfg, secrets.S3SecretKey, ContentHash(blob), time.Now().UTC())
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("S3 upload returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func GetS3Object(ctx context.Context, cfg Config, secrets Secrets, relKey string) ([]byte, error) {
	target, err := s3KeyURL(cfg, relKey)
	if err != nil {
		return nil, err
	}
	if cfg.S3AccessKey == "" || secrets.S3SecretKey == "" {
		return nil, errors.New("S3 access key and secret key are required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	signS3(req, cfg, secrets.S3SecretKey, ContentHash(nil), time.Now().UTC())
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrRemoteNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("S3 download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxArchiveBlobBytes+1))
}

func webdavDirKeyURL(cfg Config, relKey string) (string, error) {
	u, err := ValidateEndpoint(cfg.WebDAVEndpoint)
	if err != nil {
		return "", err
	}
	base := strings.Trim(strings.TrimSpace(cfg.WebDAVPath), "/")
	key := strings.TrimLeft(relKey, "/")
	if base != "" {
		key = base + "/" + key
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/") + "/" + key
	copyURL.RawPath = ""
	return copyURL.String(), nil
}

func PutWebDAVObject(ctx context.Context, cfg Config, secrets Secrets, relKey string, blob []byte) error {
	target, err := webdavDirKeyURL(cfg, relKey)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(blob))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if cfg.WebDAVUsername != "" || secrets.WebDAVPassword != "" {
		req.SetBasicAuth(cfg.WebDAVUsername, secrets.WebDAVPassword)
	}
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WebDAV upload returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func GetWebDAVObject(ctx context.Context, cfg Config, secrets Secrets, relKey string) ([]byte, error) {
	target, err := webdavDirKeyURL(cfg, relKey)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if cfg.WebDAVUsername != "" || secrets.WebDAVPassword != "" {
		req.SetBasicAuth(cfg.WebDAVUsername, secrets.WebDAVPassword)
	}
	client := &http.Client{Timeout: remoteTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, RedactError(err, secrets)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrRemoteNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("WebDAV download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxArchiveBlobBytes+1))
}
