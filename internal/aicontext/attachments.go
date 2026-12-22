package aicontext

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"markstack/internal/workspace"
)

const MaxVaultCapsules = 5

var inlineAtMentionPattern = regexp.MustCompile(`@\[\[([^\]\r\n]+)\]\]`)

type VaultCapsule struct {
	DocumentID int
	Path       string
	Relative   string
	Heading    string
	Label      string
}

func VaultCapsulesForPrompt(root string, capsules []VaultCapsule, rawPrompt string, limit int) []VaultCapsule {
	merged := slices.Clone(capsules)
	if root == "" {
		return merged
	}
	daemon, err := workspace.GetVaultDaemon(root)
	if err == nil && daemon != nil {
		for _, m := range inlineAtMentionPattern.FindAllStringSubmatch(rawPrompt, limit) {
			if len(m) < 2 {
				continue
			}
			target, heading, _ := strings.Cut(strings.TrimSpace(m[1]), "#")
			notes := daemon.MatchWikilinks(target, 2)
			var chosen *workspace.WikilinkCandidate
			for i := range notes {
				if !notes[i].CreateNew && notes[i].RelPath != "" {
					chosen = &notes[i]
					break
				}
			}
			if chosen == nil {
				continue
			}
			absPath := filepath.Join(root, filepath.FromSlash(chosen.RelPath))
			short := strings.TrimSuffix(filepath.Base(chosen.RelPath), filepath.Ext(chosen.RelPath))
			lbl := "@" + short
			if heading != "" {
				lbl += "#" + heading
			}
			if !slices.ContainsFunc(merged, func(c VaultCapsule) bool { return c.Path == absPath && c.Heading == heading }) {
				merged = append(merged, VaultCapsule{Path: absPath, Relative: chosen.RelPath, Heading: heading, Label: lbl})
			}
		}
	}
	return merged
}

func ResolveVaultCapsulesForPrompt(root string, capsules []VaultCapsule, rawPrompt string) (string, []workspace.NoteSnippet) {
	if root == "" {
		return "", nil
	}
	merged := VaultCapsulesForPrompt(root, capsules, rawPrompt, MaxVaultCapsules)
	if len(merged) == 0 {
		return "", nil
	}
	var buf strings.Builder
	var snippets []workspace.NoteSnippet
	for _, cap := range merged[:min(len(merged), MaxVaultCapsules)] {
		snapshot, err := workspace.LoadWorkspaceMarkdown(root, filepath.FromSlash(cap.Relative))
		if err != nil {
			continue
		}
		textBody := strings.ReplaceAll(snapshot.Text, "\r\n", "\n")
		if cap.Heading != "" {
			if sec := ExtractMarkdownSectionByHeading(textBody, cap.Heading); sec != "" {
				textBody = sec
			}
		}
		textBody = BoundedUTF8Slice(strings.TrimSpace(textBody), 12<<10)
		if textBody == "" {
			continue
		}
		buf.WriteString("[[")
		buf.WriteString(cap.Relative)
		if cap.Heading != "" {
			buf.WriteByte('#')
			buf.WriteString(cap.Heading)
		}
		buf.WriteString("]]\n")
		buf.WriteString(textBody)
		buf.WriteString("\n\n")
		snippets = append(snippets, workspace.NoteSnippet{
			Path:     cap.Path,
			Relative: cap.Relative,
			Heading:  cap.Heading,
			Snippet:  BoundedUTF8Slice(textBody, 360),
		})
	}
	return strings.TrimSpace(buf.String()), snippets
}

func ExtractMarkdownSectionByHeading(source, targetHeading string) string {
	headings := ExtractHeadings(source)
	want := strings.ToLower(strings.TrimSpace(targetHeading))
	for i, h := range headings {
		if strings.ToLower(strings.TrimSpace(h.Title)) != want {
			continue
		}
		secEnd := len(source)
		for j := i + 1; j < len(headings); j++ {
			if headings[j].Level <= h.Level {
				secEnd = headings[j].Start
				break
			}
		}
		return source[h.Start:secEnd]
	}
	return ""
}
