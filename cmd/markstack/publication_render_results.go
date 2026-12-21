package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
)

func (out *publicationResult) sourceOffset(at int) (int, bool) {
	offset, direct := out.citations.SourceOffset(at)
	offset, original := out.embeds.SourceOffset(offset)
	return offset, direct && original
}

// A generated paragraph can only point to its enclosing reference. A repair
// must match the entire unchanged source range byte for byte.
func (out *publicationResult) mapFindings(source, expanded string) {
	if len(out.embeds) == 0 && len(out.citations) == 0 {
		return
	}
	last, line := 0, 1
	for i := range out.issues {
		issue := &out.issues[i]
		from, to, direct := out.citations.SourceRange(issue.Start, issue.End)
		from, to, exact := out.embeds.SourceRange(from, to)
		if from < 0 || from >= len(source) {
			issue.Start, issue.End, issue.Line = -1, -1, 0
			issue.Generated, issue.Replacement = true, ""
			continue
		}
		if !direct || !exact || to < from || to > len(source) || source[from:to] != expanded[issue.Start:issue.End] {
			to = from
			issue.Generated, issue.Replacement = true, ""
		}
		line += strings.Count(source[last:from], "\n")
		last = from
		issue.Start, issue.End, issue.Line = from, to, line
	}
}

// Image aliases replace destinations inside a line. Walk both versions once
// and translate only verified line starts. Includes and citations are handled
// by the caller because they may insert whole paragraphs.
func proofSourceOffsets(starts []int, prepared []byte, source string) []int {
	if string(prepared) == source {
		return starts
	}
	if bytes.Count(prepared, []byte{'\n'}) != strings.Count(source, "\n") {
		return nil
	}
	mapped := slices.Clone(starts)
	rendered, raw := 0, 0
	for i, pos := range starts {
		if pos < 0 {
			continue
		}
		if pos < rendered || pos >= len(prepared) {
			return nil
		}
		for rendered < pos {
			a := bytes.IndexByte(prepared[rendered:pos], '\n')
			b := strings.IndexByte(source[raw:], '\n')
			if a < 0 || b < 0 {
				return nil
			}
			rendered += a + 1
			raw += b + 1
		}
		mapped[i] = raw
	}
	return mapped
}

// Map using checked coordinates before converting the block starts back to
// source offsets. Multiple generated blocks may share a single source line.
func (out *publicationResult) locateProofIssues(source string) {
	if len(out.starts) == 0 || !slices.IsSorted(out.starts) || len(out.issues) == 0 && len(out.proof.Tables) == 0 {
		return
	}
	unique := func(i int) bool {
		return out.starts[i] >= 0 &&
			(i == 0 || out.starts[i-1] != out.starts[i]) &&
			(i+1 == len(out.starts) || out.starts[i+1] != out.starts[i])
	}
	pages := make([]int, len(out.starts)+1)
	for i, page := range out.proof.Pages {
		for _, op := range page {
			if !op.Running && op.Block > 0 && op.Block < len(pages) && pages[op.Block] == 0 {
				pages[op.Block] = i + 1
			}
		}
	}
	for i := range out.issues {
		issue := &out.issues[i]
		block := sort.Search(len(out.starts), func(j int) bool { return out.starts[j] > issue.CheckedStart })
		if block > 0 && unique(block-1) {
			issue.Block, issue.Page = block, pages[block]
		}
	}
	// A column count is only a hint before layout. Keep it when we don't
	// have a complete proof, and use measured cell widths when we do.
	reported := make(map[int]bool)
	out.issues = slices.DeleteFunc(out.issues, func(issue publication.Issue) bool {
		if issue.Kind == "wide-table" {
			reported[issue.Block] = true
			// Nested tables share their container's block ID. Its last
			// measurement cannot prove that every table in the block fits.
			return issue.Block > 0 && issue.Block <= len(out.proof.BlockTags) &&
				out.proof.BlockTags[issue.Block-1] == "table" && out.proof.Tables[issue.Block].Fits()
		}
		return issue.Kind == "wide-code" && out.proof.WrappedCode[issue.Block]
	})
	if len(out.proof.Tables) == 0 {
		return
	}
	// Even a short row can overflow on narrow sheets. Walk source blocks
	// in order so line numbers stay linear and repeated titles are harmless.
	initial := len(out.issues)
	last, line := 0, 1
	for i := range out.proof.BlockTags {
		if i >= len(out.starts) || reported[i+1] || !unique(i) {
			continue
		}
		table := out.proof.Tables[i+1]
		if !table.Previewed || table.Fits() {
			continue
		}
		if len(out.issues) >= publication.MaxIssues {
			out.omittedPageIssues++
			continue
		}
		at, direct := out.sourceOffset(out.starts[i])
		if at < last || at >= len(source) {
			continue
		}
		line += strings.Count(source[last:at], "\n")
		last = at
		out.issues = append(out.issues, publication.Issue{
			Kind: "wide-table", Severity: publication.Warning, Block: i + 1, Page: table.FirstPage,
			Start: at, End: at, Line: line, CheckedStart: out.starts[i], Generated: !direct,
			ZH: "表格过宽", EN: "Wide table",
		})
	}
	if len(out.issues) > initial {
		sort.SliceStable(out.issues, func(i, j int) bool { return out.issues[i].CheckedStart < out.issues[j].CheckedStart })
	}
}
func (out *publicationResult) findingCount() int {
	return len(out.issues) + out.omittedPageIssues
}
func (out *publicationResult) pageFindings(source string) {
	line, offset := 1, 0
	for i, page := range out.proof.Pages {
		var last, lastY int
		var heading, singleLine bool
		for _, op := range page {
			if op.Block <= 0 || op.Running || op.Text == "" && op.Image == "" && op.Scene == nil {
				continue
			}
			if op.Block != last {
				lastY, singleLine = int(op.Y*2), true
			} else if int(op.Y*2) != lastY {
				singleLine = false
			}
			last, heading = op.Block, op.Heading
		}
		if last == 0 || last > len(out.starts) || i+1 >= len(out.proof.Pages) {
			continue
		}
		var next, count int
		var y float64
		for _, op := range out.proof.Pages[i+1] {
			if op.Running || op.Block <= 0 || (op.Text == "" && op.Image == "" && op.Scene == nil) {
				continue
			}
			if next == 0 {
				next = op.Block
			}
			if next != op.Block {
				break
			}
			if count == 0 || y != op.Y {
				count++
				y = op.Y
				if count == 2 {
					break
				}
			}
		}
		if next == 0 {
			continue
		}
		// A block that reaches the last partially recorded sheet may continue
		// beyond the proof. Its absence from the issue list is not a resolution.
		out.verifiedThrough = max(out.verifiedThrough, min(last, next-1))
		// A continued chart or table is a whole graphical unit, not a lone
		// line of prose. In particular it must not trigger another repair.
		if last == next && last <= len(out.proof.BlockTags) {
			tag := out.proof.BlockTags[last-1]
			if tag == "markstack-vector" || tag == "table" && out.proof.Tables[last].RepeatedHeader {
				continue
			}
		}
		start := out.starts[last-1]
		if start < 0 || start >= len(source) {
			continue
		}
		issue := publication.Issue{Start: start, End: start, Severity: publication.Warning, Number: i + 1, Page: i + 1, Block: last}
		switch {
		case heading && next != last:
			issue.Kind = "orphan-heading"
			issue.ZH = "第 %d 页末仅有标题"
			issue.EN = "Heading at foot of page %d"
		case last == next && (singleLine || count == 1 && (!out.proof.Truncated || i+2 < len(out.proof.Pages))):
			issue.Kind = "orphan-line"
			issue.ZH = "第 %d 页附近有跨页孤行"
			issue.EN = "Isolated line near page %d"
		default:
			continue
		}
		if out.stranded == nil {
			out.stranded = make(map[int]bool)
		}
		out.stranded[last] = true
		if len(out.issues) >= publication.MaxIssues {
			out.omittedPageIssues++
			continue
		}
		if start < offset {
			offset, line = 0, 1
		}
		line += strings.Count(source[offset:start], "\n")
		offset = start
		issue.Line = line
		out.issues = append(out.issues, issue)
	}
}

// Only bytes actually loaded for the preview can be sent after confirmation.
// A retry must never reopen a replaced attachment or expand a changed include.
type uploadPreview struct {
	source []byte
	bodies map[string][]byte
	names  map[int]string
}

func (p uploadPreview) load(name string) ([]byte, error) {
	if data, ok := p.bodies[name]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}
func (p uploadPreview) mapReferences(source string) {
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
func (out *publicationResult) updatePending() {
	pending := make(map[string]bool)
	for _, name := range out.clip.LocalImagesPending {
		pending[name] = true
	}
	out.issues = slices.DeleteFunc(out.issues, func(issue publication.Issue) bool {
		name, known := out.upload.names[issue.CheckedStart]
		return issue.Kind == "pending" && (!known && len(pending) == 0 || known && !pending[name])
	})
}

// Receipts last for the preview and its retries, including offline re-renders.
type uploadReceipt struct {
	cfg     imagehost.Config
	upload  func(context.Context, imagehost.Config, string, []byte, string) (string, error)
	mu      sync.Mutex
	sending sync.Mutex
	urls    map[[32]byte]string
}

func newUploadReceipt(s *model) *uploadReceipt {
	cfg := s.imageHost.cfg
	cfg.HTTP.Headers = maps.Clone(cfg.HTTP.Headers)
	cfg.Local.AuthorizedRoots = slices.Clone(cfg.Local.AuthorizedRoots)
	cfg.CredentialRefs = maps.Clone(cfg.CredentialRefs)
	cfg.CredentialCleanupRefs = maps.Clone(cfg.CredentialCleanupRefs)
	send := s.imageHost.upload
	if send == nil {
		send = imagehost.Upload
	}
	return &uploadReceipt{cfg: cfg, upload: send, urls: map[[32]byte]string{}}
}
func (r *uploadReceipt) matches(cfg imagehost.Config) bool {
	return r != nil && reflect.DeepEqual(r.cfg, cfg)
}
func (r *uploadReceipt) cached(_ string, body []byte) (string, error) {
	key := sha256.Sum256(body)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.urls[key], nil
}
func (r publicationRequest) uploadImages(ctx context.Context, receipt *uploadReceipt, preview uploadPreview) (exporthtml.PublishResult, error) {
	if r.options.Target != publication.WeChat || receipt == nil || (receipt.cfg.Mode != imagehost.ModeHTTP && receipt.cfg.Mode != imagehost.ModeS3) {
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
		if _, err := decodeRichImage(body); err != nil {
			return "", err
		}
		result, err := uploadPublicationImage(ctx, receipt.cfg, receipt.upload, name, body)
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
