package session

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Empty Active means the built-in export. Each format retains its own choice.
type ExportLibrary struct {
	DOCX TemplateSet `json:"docx"`
	PDF  TemplateSet `json:"pdf"`
	HTML TemplateSet `json:"html"`
}

type TemplateSet struct {
	Active string           `json:"active,omitempty"`
	Items  []ExportTemplate `json:"items,omitempty"`
}

type ExportTemplate struct {
	Name      string `json:"name"`
	File      string `json:"file,omitempty"`
	CSSFile   string `json:"cssFile,omitempty"`
	Header    string `json:"header,omitempty"`
	Footer    string `json:"footer,omitempty"`
	Author    string `json:"author,omitempty"`
	ExtraHTML string `json:"extraHTML,omitempty"`
	BreakH1   bool   `json:"breakH1,omitempty"`
}

func (lib *ExportLibrary) Set(format string) TemplateSet {
	if lib == nil {
		return TemplateSet{}
	}
	switch format {
	case "docx":
		return lib.DOCX
	case "pdf":
		return lib.PDF
	case "html":
		return lib.HTML
	}
	return TemplateSet{}
}

func (s TemplateSet) Current() ExportTemplate {
	for _, item := range s.Items {
		if item.Name == s.Active {
			return item
		}
	}
	return ExportTemplate{}
}

// Use a new library when editing so concurrent exports and a failed settings
// write cannot see a partially updated list.
func (lib *ExportLibrary) With(format string, set TemplateSet) *ExportLibrary {
	var next ExportLibrary
	if lib != nil {
		next = *lib
	}
	set.Items = slices.Clone(set.Items)
	switch format {
	case "docx":
		next.DOCX = set
	case "pdf":
		next.PDF = set
	case "html":
		next.HTML = set
	}
	if len(next.PDF.Items)+len(next.DOCX.Items)+len(next.HTML.Items) == 0 {
		return nil
	}
	return &next
}

func (lib *ExportLibrary) valid() bool {
	if lib == nil {
		return true
	}
	for _, set := range []TemplateSet{lib.DOCX, lib.PDF, lib.HTML} {
		names := make(map[string]bool)
		for _, item := range set.Items {
			if item.Name == "" || strings.TrimSpace(item.Name) != item.Name || len(item.Name) > 256 || names[item.Name] {
				return false
			}
			names[item.Name] = true
			for _, value := range []string{item.Name, item.File, item.CSSFile, item.Header, item.Footer, item.Author, item.ExtraHTML} {
				if len(value) > 64<<10 || !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
					return false
				}
			}
			if strings.ContainsAny(item.Name+item.File+item.CSSFile+item.Author, "\r\n") {
				return false
			}
		}
		if set.Active != "" && !names[set.Active] {
			return false
		}
	}
	return true
}
