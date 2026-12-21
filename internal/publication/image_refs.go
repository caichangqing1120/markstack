package publication

import (
	"bytes"
	"sort"
	"strings"

	htmlnode "golang.org/x/net/html"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

func TargetIRKind(target Target) string {
	switch target {
	case PDF:
		return "pdf"
	case DOCX:
		return "docx"
	default:
		return ""
	}
}

func CollectImageRefs(expanded []byte, rich bool, observed []string) (localRefs, remoteRefs []string) {
	set := make(map[string]bool)
	add := func(dest string) {
		dest = strings.TrimSpace(dest)
		if dest != "" {
			set[dest] = true
		}
	}
	if !rich {
		for _, ref := range markdownmedia.ImageReferences(expanded) {
			add(ref.Destination)
		}
		for _, link := range workspace.ParseWikiLinks(expanded) {
			if link.Embed {
				add(link.Target)
			}
		}
	} else if root, err := htmlnode.Parse(bytes.NewReader(expanded)); err == nil {
		var walk func(*htmlnode.Node)
		walk = func(node *htmlnode.Node) {
			if node.Type == htmlnode.ElementNode && strings.EqualFold(node.Data, "img") {
				for _, attr := range node.Attr {
					if strings.EqualFold(attr.Key, "src") {
						add(attr.Val)
					}
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(root)
	}
	for _, dest := range observed {
		add(dest)
	}
	for dest := range set {
		if IsRemoteImage(dest) {
			remoteRefs = append(remoteRefs, dest)
		} else {
			localRefs = append(localRefs, dest)
		}
	}
	sort.Strings(localRefs)
	sort.Strings(remoteRefs)
	return localRefs, remoteRefs
}

func IsRemoteImage(destination string) bool {
	return strings.HasPrefix(strings.ToLower(destination), "https:") || strings.HasPrefix(strings.ToLower(destination), "http:")
}
