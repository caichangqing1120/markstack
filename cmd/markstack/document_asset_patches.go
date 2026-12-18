package main

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

// The parser has already accepted a complete img tag. Walk whole attributes
// so quoted alt text containing "src=" can never be mistaken for the URL.
var assetAttribute = regexp.MustCompile(`^[[:space:]]+([^[:space:]=/>]+)[[:space:]]*=[[:space:]]*("[^"]*"|'[^']*'|[^[:space:]>]+)`)

func assetReferencePatch(ref markdownmedia.ImageReference, target string) (workspace.TextPatch, error) {
	if !ref.HTML {
		return workspace.TextPatch(ref.Rename(target)), nil
	}
	raw := ref.RawHTML
	var patch workspace.TextPatch
	for at := 4; at < len(raw); {
		match := assetAttribute.FindStringSubmatchIndex(raw[at:])
		if match == nil {
			break
		}
		if strings.EqualFold(raw[at+match[2]:at+match[3]], "src") {
			if patch.Text != "" {
				return workspace.TextPatch{}, workspace.ErrSourceProvenance
			}
			start, end := at+match[4], at+match[5]
			if raw[start] == '"' || raw[start] == '\'' {
				start++
				end--
			} else if end == len(raw)-1 && strings.HasSuffix(raw[start:end], "/") {
				end--
			}
			if strings.TrimSpace(html.UnescapeString(raw[start:end])) != ref.Destination {
				return workspace.TextPatch{}, workspace.ErrSourceProvenance
			}
			patch = workspace.TextPatch{Start: ref.Start + start, End: ref.Start + end, Text: target}
		}
		at += match[1]
	}
	if patch.Text == "" {
		return patch, workspace.ErrSourceProvenance
	}
	return patch, nil
}

// An image in another image's alt text starts later, but its destination
// comes first. Order the actual edits before projecting or mapping a caret.
func orderAssetPatches(patches []workspace.TextPatch, size int) error {
	sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
	last := 0
	for _, p := range patches {
		if p.Start < last || p.End < p.Start || p.End > size {
			return workspace.ErrSourceProvenance
		}
		last = p.End
	}
	return nil
}

// Editor selections count runes, while Markdown source patches count bytes.
func assetCaretAfter(source string, patches []workspace.TextPatch, caret int) int {
	position, runes, delta := 0, 0, 0
	for _, p := range patches {
		start := runes + utf8.RuneCountInString(source[position:p.Start])
		if caret < start {
			break
		}
		removed := utf8.RuneCountInString(source[p.Start:p.End])
		added := utf8.RuneCountInString(p.Text)
		if caret < start+removed {
			return start + delta + min(caret-start, added)
		}
		delta += added - removed
		position = p.End
		runes = start + removed
	}
	return caret + delta
}
