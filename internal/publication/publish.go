package publication

import (
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"markstack/internal/exporthtml"
	"markstack/internal/imagecodec"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
)

// Only bytes actually loaded for the preview can be sent after confirmation.
// A retry must never reopen a replaced attachment or expand a changed include.
type UploadPreview struct {
	source []byte
	bodies map[string][]byte
	names  map[int]string
}

func (p UploadPreview) load(name string) ([]byte, error) {
	if data, ok := p.bodies[name]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}
func (p UploadPreview) mapReferences(source string) {
	original := markdownmedia.ImageReferences([]byte(source))
	prepared := markdownmedia.ImageReferences(p.source)
	if len(original) != len(prepared) {
		return
	}
	for i, ref := range prepared {
		if _, local, err := markdownmedia.ReadLocalImage(ref.Destination, p.load); err == nil {
			p.names[original[i].Start] = local
		}
	}
}
func (out *Result) UpdatePending() {
	pending := make(map[string]bool)
	for _, name := range out.Clip.LocalImagesPending {
		pending[name] = true
	}
	out.Issues = slices.DeleteFunc(out.Issues, func(issue Issue) bool {
		name, known := out.Upload.names[issue.CheckedStart]
		return issue.Kind == "pending" && (!known && len(pending) == 0 || known && !pending[name])
	})
}

// Receipts last for the preview and its retries, including offline re-renders.
type UploadReceipt struct {
	cfg     imagehost.Config
	upload  func(context.Context, imagehost.Config, string, []byte, string) (string, error)
	mu      sync.Mutex
	sending sync.Mutex
	urls    map[[32]byte]string
}

func NewUploadReceipt(cfg imagehost.Config, send func(context.Context, imagehost.Config, string, []byte, string) (string, error)) *UploadReceipt {
	cfg.HTTP.Headers = maps.Clone(cfg.HTTP.Headers)
	cfg.Local.AuthorizedRoots = slices.Clone(cfg.Local.AuthorizedRoots)
	cfg.CredentialRefs = maps.Clone(cfg.CredentialRefs)
	cfg.CredentialCleanupRefs = maps.Clone(cfg.CredentialCleanupRefs)

	if send == nil {
		send = imagehost.Upload
	}
	return &UploadReceipt{cfg: cfg, upload: send, urls: map[[32]byte]string{}}
}
func (r *UploadReceipt) Matches(cfg imagehost.Config) bool {
	return r != nil && reflect.DeepEqual(r.cfg, cfg)
}
func (r *UploadReceipt) cached(_ string, body []byte) (string, error) {
	key := sha256.Sum256(body)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.urls[key], nil
}
func (r Build) UploadImages(ctx context.Context, receipt *UploadReceipt, preview UploadPreview) (exporthtml.PublishResult, error) {
	if r.Options.Target != WeChat || receipt == nil || (receipt.cfg.Mode != imagehost.ModeHTTP && receipt.cfg.Mode != imagehost.ModeS3) {
		return exporthtml.PublishResult{}, imagehost.ErrLocal
	}
	if err := ctx.Err(); err != nil {
		return exporthtml.PublishResult{}, err
	}
	opts := r.clipboardOptions(preview.load)
	failed := map[[32]byte]error{}
	var firstErr error
	opts.UploadImage = func(name string, body []byte) (remote string, err error) {
		defer func() {
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		key := sha256.Sum256(body)
		receipt.sending.Lock()
		defer receipt.sending.Unlock()
		if value, _ := receipt.cached(name, body); value != "" {
			return value, nil
		}
		if prev := failed[key]; prev != nil {
			return "", prev
		}
		if _, err := imagecodec.DecodePreview(body); err != nil {
			return "", err
		}
		result, err := UploadImage(ctx, receipt.cfg, receipt.upload, name, body)
		if err != nil {
			failed[key] = err
			return "", err
		}
		receipt.mu.Lock()
		receipt.urls[key] = result
		receipt.mu.Unlock()
		return result, nil
	}
	clip, err := exporthtml.RenderPublishHTML(preview.source, opts)
	return clip, errors.Join(err, ctx.Err(), firstErr)
}

func UploadImage(ctx context.Context, cfg imagehost.Config, upload func(context.Context, imagehost.Config, string, []byte, string) (string, error), relative string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name := filepath.Base(filepath.FromSlash(relative))
	if name == "" || name == "." || name == "/" {
		name = "image.png"
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	mime := markdownmedia.ImageMimeForExt(filepath.Ext(name))
	if detected := http.DetectContentType(data); strings.HasPrefix(detected, "image/") {
		mime = detected
	}
	remoteURL, err := upload(uploadCtx, cfg, name, data, mime)
	if err != nil {
		return "", err
	}
	if err := imagehost.ValidateURL(remoteURL); err != nil {
		return "", err
	}
	return remoteURL, nil
}
