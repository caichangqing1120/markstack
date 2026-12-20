package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const referenceResultLimit = 500

var errReferenceLimit = errors.New("workspace reference scan limit reached")

type ReferenceFile struct {
	Relative string
	Info     os.FileInfo
	Source   []byte
	Text     []byte
	Encoding TextEncoding
}

func ScanReferenceFiles(ctx context.Context, directory string, audit bool, visit func(ReferenceFile) error) (incomplete bool, err error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return false, err
	}
	defer root.Close()
	entriesLeft, documentsLeft, bytesLeft := 50_000, 4_000, int64(128<<20)
	var walk func(string, int) error
	walk = func(relative string, depth int) error {
		if depth > 64 {
			return errReferenceLimit
		}
		folder, err := root.Open(relative)
		if err != nil {
			return err
		}
		defer folder.Close()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			entries, readErr := folder.ReadDir(128)
			for _, entry := range entries {
				if err := ctx.Err(); err != nil {
					return err
				}
				entriesLeft--
				if entriesLeft < 0 {
					return errReferenceLimit
				}
				name := entry.Name()
				if strings.EqualFold(name, ".git") || !audit && (strings.HasPrefix(name, ".") || ShouldSkipDir(name)) {
					continue
				}
				child := filepath.Join(relative, name)
				if entry.Type()&os.ModeSymlink != 0 {
					if audit {
						incomplete = true
					}
					continue
				}
				if entry.IsDir() {
					if err := walk(child, depth+1); err != nil {
						return err
					}
					continue
				}
				if !entry.Type().IsRegular() {
					continue
				}
				markdown := IsMarkdown(child)
				rich := audit && KindOf(child) == RichHTMLKind
				if !markdown && !audit {
					continue
				}
				info, err := root.Lstat(child)
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					incomplete = true
					continue
				}
				file := ReferenceFile{Relative: filepath.ToSlash(child), Info: info}
				if markdown || rich {
					if info.Size() > MaxDocumentSize {
						incomplete = true
						continue
					}
					documentsLeft--
					if documentsLeft < 0 || info.Size() > bytesLeft {
						return errReferenceLimit
					}
					raw, err := readReferenceSource(root, child, info)
					if err != nil {
						return err
					}
					bytesLeft -= int64(len(raw))
					decoded, decodeErr := DecodeText(raw)
					if decodeErr != nil {
						incomplete = true
						continue
					}
					file.Source = raw
					file.Text = []byte(decoded.Text)
					file.Encoding = decoded.Encoding
				}
				if err := visit(file); err != nil {
					return err
				}
			}
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	err = walk(".", 0)
	if errors.Is(err, errReferenceLimit) {
		return true, nil
	}
	return incomplete, err
}

func readReferenceSource(root *os.Root, relative string, expected os.FileInfo) ([]byte, error) {
	file, err := root.Open(relative)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !SameFileRevision(expected, opened) {
		return nil, ErrConflict
	}
	raw, err := io.ReadAll(io.LimitReader(file, expected.Size()+1))
	if err != nil {
		return nil, err
	}
	current, err := root.Lstat(relative)
	if err != nil || int64(len(raw)) != expected.Size() || !SameFileRevision(expected, current) {
		return nil, ErrConflict
	}
	return raw, nil
}

var referenceParser = goldmark.New(goldmark.WithExtensions(extension.GFM))

func WalkMarkdownReferences(ctx context.Context, source []byte, visit func(ast.Node) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parsed := referenceParser.Parser().Parse(text.NewReader(source))
	return ast.Walk(parsed, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if err := ctx.Err(); err != nil {
			return ast.WalkStop, err
		}
		return ast.WalkContinue, visit(node)
	})
}

func MarkdownReferencePath(relative string, destination []byte) string {
	destination = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(destination)))
	return RelativeReferencePath(relative, string(destination))
}

func RelativeReferencePath(relative, destination string) string {
	value, err := url.Parse(strings.ReplaceAll(destination, `\`, "/"))
	if err != nil || value.Scheme != "" || value.Host != "" || value.User != nil || value.Opaque != "" {
		return ""
	}
	decoded := strings.ReplaceAll(value.Path, `\`, "/")
	if decoded == "" || strings.HasPrefix(decoded, "/") || strings.ContainsRune(decoded, ':') || strings.ContainsFunc(decoded, unicode.IsControl) {
		return ""
	}
	resolved := path.Join(path.Dir(relative), decoded)
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") || !filepath.IsLocal(filepath.FromSlash(resolved)) {
		return ""
	}
	return resolved
}

type Backlink struct {
	Relative    string
	Line        int
	ByteOffset  int
	Context     string
	Fingerprint [sha256.Size]byte
}

func Backlinks(ctx context.Context, root, target string) ([]Backlink, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) || !IsMarkdown(relative) {
		return nil, false, ErrOutsideWorkspace
	}
	relative = filepath.ToSlash(relative)
	targetBaseLower := strings.ToLower(path.Base(relative))
	wikiIdx := NewWikiLinkIndex([]string{relative})
	type pendingWikiBacklink struct {
		target string
		hit    Backlink
	}
	var pendingWiki []pendingWikiBacklink
	var links []Backlink

	scanFile := func(relSlash string, rawSource, source []byte, knownEntry *VaultNoteEntry, entryFresh bool) error {
		var fingerprint [sha256.Size]byte
		hasFingerprint := false
		fileFingerprint := func() [sha256.Size]byte {
			if !hasFingerprint {
				fingerprint = sha256.Sum256(rawSource)
				hasFingerprint = true
			}
			return fingerprint
		}
		if bytes.Contains(source, []byte("](")) || bytes.Contains(source, []byte("]:")) {
			lineStart, lineNumber := 0, 1
			err := WalkMarkdownReferences(ctx, source, func(node ast.Node) error {
				link, ok := node.(*ast.Link)
				if !ok || !sameReferencePath(root, relative, MarkdownReferencePath(relSlash, link.Destination)) {
					return nil
				}
				if len(links) == referenceResultLimit {
					return errReferenceLimit
				}
				offset := link.Pos()
				if offset < lineStart || offset >= len(source) {
					return nil
				}
				for {
					advance := bytes.IndexByte(source[lineStart:offset], '\n')
					if advance < 0 {
						break
					}
					lineStart += advance + 1
					lineNumber++
				}
				end := bytes.IndexByte(source[offset:], '\n')
				if end < 0 {
					end = len(source) - offset
				}
				line := bytes.TrimSuffix(source[lineStart:offset+end], []byte{'\r'})
				links = append(links, Backlink{relSlash, lineNumber, offset, searchPreview(line, offset-lineStart), fileFingerprint()})
				return nil
			})
			if err != nil {
				return err
			}
		}
		needWikiScan := bytes.Contains(source, []byte("[["))
		if needWikiScan && entryFresh && knownEntry != nil {
			needWikiScan = false
			for _, wl := range knownEntry.WikiOut {
				if !wl.Embed && wl.Target != "" && wikiTargetMayMatchBase(wl.Target, targetBaseLower) {
					needWikiScan = true
					break
				}
			}
		}
		if needWikiScan {
			for _, wl := range ParseWikiLinks(source) {
				if wl.Embed || wl.Target == "" || !wikiTargetMayMatchBase(wl.Target, targetBaseLower) {
					continue
				}
				end := bytes.IndexByte(source[wl.Start:], '\n')
				if end < 0 {
					end = len(source) - wl.Start
				}
				line := bytes.TrimSuffix(source[wl.LineStart:wl.Start+end], []byte{'\r'})
				pendingWiki = append(pendingWiki, pendingWikiBacklink{
					target: wl.Target,
					hit:    Backlink{relSlash, wl.Line, wl.Start, searchPreview(line, wl.Start-wl.LineStart), fileFingerprint()},
				})
			}
		}
		return nil
	}

	var incomplete bool
	usedSnapshot := false
	if daemon := PeekVaultDaemon(root); daemon != nil {
		if snap := daemon.Snapshot(); snap != nil && snap.Ready {
			rootHandle, openErr := os.OpenRoot(root)
			if openErr == nil {
				defer rootHandle.Close()
				usedSnapshot = true
				for _, relSlash := range snap.SortedRels {
					wikiIdx.Add(relSlash)
				}
				if len(snap.SortedRels) >= maxVaultDaemonNotes {
					incomplete = true
				}
				bytesLeft := int64(128 << 20)
				for _, relSlash := range snap.SortedRels {
					if err = ctx.Err(); err != nil {
						break
					}
					relOS := filepath.FromSlash(relSlash)
					info, statErr := rootHandle.Lstat(relOS)
					if statErr != nil {
						if errors.Is(statErr, os.ErrNotExist) {
							continue
						}
						err = statErr
						break
					}
					if !info.Mode().IsRegular() || info.Size() > MaxDocumentSize {
						incomplete = true
						continue
					}
					if info.Size() > bytesLeft {
						incomplete = true
						break
					}
					raw, readErr := readReferenceSource(rootHandle, relOS, info)
					if readErr != nil {
						if errors.Is(readErr, os.ErrNotExist) || errors.Is(readErr, ErrConflict) {
							incomplete = true
							continue
						}
						err = readErr
						break
					}
					bytesLeft -= int64(len(raw))
					var source []byte
					if !bytes.HasPrefix(raw, []byte{0xff, 0xfe}) && !bytes.HasPrefix(raw, []byte{0xfe, 0xff}) && utf8.Valid(raw) {
						if bytes.IndexByte(raw, 0) >= 0 {
							incomplete = true
							continue
						}
						source = bytes.TrimPrefix(raw, utf8BOM)
					} else {
						decoded, decodeErr := DecodeText(raw)
						if decodeErr != nil {
							incomplete = true
							continue
						}
						source = []byte(decoded.Text)
					}
					entry := snap.Notes[relSlash]
					fresh := entry != nil && entry.Size == info.Size() && entry.ModTimeNano == info.ModTime().UnixNano()
					scanErr := scanFile(relSlash, raw, source, entry, fresh)
					if errors.Is(scanErr, errReferenceLimit) {
						incomplete = true
						break
					}
					if scanErr != nil {
						err = scanErr
						break
					}
				}
			}
		}
	}

	if !usedSnapshot {
		incomplete, err = ScanReferenceFiles(ctx, root, false, func(file ReferenceFile) error {
			wikiIdx.Add(file.Relative)
			return scanFile(file.Relative, file.Source, file.Text, nil, false)
		})
	}
	if err == nil {
		for _, cand := range pendingWiki {
			resolved, ok := wikiIdx.Resolve(cand.hit.Relative, cand.target)
			if !ok || !sameReferencePath(root, relative, resolved) {
				continue
			}
			if len(links) == referenceResultLimit {
				incomplete = true
				break
			}
			links = append(links, cand.hit)
		}
	}
	sort.SliceStable(links, func(left, right int) bool { return links[left].Relative < links[right].Relative })
	return links, incomplete, err
}

func wikiTargetMayMatchBase(rawTarget, targetBaseLower string) bool {
	cleaned := path.Clean(strings.TrimSpace(filepath.ToSlash(rawTarget)))
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return false
	}
	base := strings.ToLower(path.Base(cleaned))
	if base == targetBaseLower {
		return true
	}
	if path.Ext(base) == "" {
		return base+".md" == targetBaseLower || base+".markdown" == targetBaseLower || base+".mdown" == targetBaseLower
	}
	return false
}

func sameReferencePath(root, target, candidate string) bool {
	if candidate == target {
		return true
	}
	if runtime.GOOS == "linux" || !strings.EqualFold(candidate, target) {
		return false
	}
	actual, err := os.Lstat(filepath.Join(root, filepath.FromSlash(candidate)))
	if err != nil || !actual.Mode().IsRegular() {
		return false
	}
	expected, err := os.Lstat(filepath.Join(root, filepath.FromSlash(target)))
	return err == nil && os.SameFile(actual, expected)
}
