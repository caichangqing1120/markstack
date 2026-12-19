package exportdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
)

const (
	maxOutput = 64 << 20
	wordNS    = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	packageNS = "http://schemas.openxmlformats.org/package/2006/"
	relsNS    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	drawingNS = "http://schemas.openxmlformats.org/drawingml/2006/"
	// A4 printable width: 11906 - 2*1800 = 8306 twips.
	pageWidth = 8306
)

var ErrTooLarge = errors.New("DOCX export is too large")

type limitedBuffer struct {
	data bytes.Buffer
	err  error
}

func (out *limitedBuffer) Write(payload []byte) (int, error) {
	if out.err == nil && len(payload) > maxOutput-out.data.Len() {
		out.err = ErrTooLarge
	}
	if out.err != nil {
		return 0, out.err
	}
	return out.data.Write(payload)
}

func (out *limitedBuffer) write(value string) {
	if out.err != nil {
		return
	}
	if len(value) > maxOutput-out.data.Len() {
		out.err = ErrTooLarge
		return
	}
	out.data.WriteString(value)
}

func (out *limitedBuffer) escape(value string) {
	if out.err == nil {
		out.err = xml.EscapeText(out, []byte(strings.Map(func(character rune) rune {
			if character < 0x20 && character != '\t' && character != '\n' && character != '\r' || character == 0xfffe || character == 0xffff {
				return -1
			}
			return character
		}, value)))
	}
}

type part struct {
	name string
	data []byte
}

func (doc *document) pack() ([]byte, error) {
	numbering := renderNumbering(doc.lists)
	hasFootnotes := len(doc.pendingFootnotes) > 0
	hasFooter := doc.footerPageNumbers && doc.footerRelID > 0
	types := renderContentTypes(hasFootnotes, hasFooter)
	var footer *limitedBuffer
	if hasFooter {
		footer = doc.renderFooter()
	}
	errs := []error{doc.body.err, doc.rels.err, doc.footnotesBody.err, doc.footnotesRels.err, numbering.err, types.err}
	if footer != nil {
		errs = append(errs, footer.err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	styles := renderStyles(doc.theme)
	if doc.reference != nil {
		styles = doc.reference.styles
	}
	parts := []part{
		{"[Content_Types].xml", types.data.Bytes()},
		{"_rels/.rels", []byte(packageRelationships)},
		{"word/document.xml", doc.body.data.Bytes()},
		{"word/styles.xml", []byte(styles)},
		{"word/numbering.xml", numbering.data.Bytes()},
		{"word/_rels/document.xml.rels", doc.rels.data.Bytes()},
	}
	if hasFootnotes {
		parts = append(parts, part{"word/footnotes.xml", doc.footnotesBody.data.Bytes()})
		if doc.footnoteRelationID > 0 {
			parts = append(parts, part{"word/_rels/footnotes.xml.rels", doc.footnotesRels.data.Bytes()})
		}
	}
	if hasFooter {
		parts = append(parts, part{"word/footer1.xml", footer.data.Bytes()})
	}
	parts = append(parts, doc.media...)
	remaining := maxOutput
	for _, item := range parts {
		if len(item.data) > remaining {
			return nil, ErrTooLarge
		}
		remaining -= len(item.data)
	}
	var output limitedBuffer
	archive := zip.NewWriter(&output)
	for _, item := range parts {
		method := uint16(zip.Deflate)
		if strings.HasPrefix(item.name, "word/media/") {
			method = zip.Store
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: item.name, Method: method})
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(item.data); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return output.data.Bytes(), nil
}

func renderContentTypes(hasFootnotes, hasFooter bool) *limitedBuffer {
	out := &limitedBuffer{}
	out.write(xml.Header + `<Types xmlns="` + packageNS + `content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/><Default Extension="svg" ContentType="image/svg+xml"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>`)
	if hasFootnotes {
		out.write(`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/>`)
	}
	if hasFooter {
		out.write(`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>`)
	}
	out.write(`</Types>`)
	return out
}

const packageRelationships = xml.Header + `<Relationships xmlns="` + packageNS + `relationships">` +
	`<Relationship Id="rId1" Type="` + relsNS + `/officeDocument" Target="word/document.xml"/></Relationships>`

func writeRelationship(out *limitedBuffer, id int, kind, target string, external bool) {
	fmt.Fprintf(out, `<Relationship Id="rId%d" Type="%s/%s" Target="`, id, relsNS, kind)
	out.escape(target)
	out.write(`"`)
	if external {
		out.write(` TargetMode="External"`)
	}
	out.write(`/>`)
}

func (doc *document) relationship(kind, target string, external bool) int {
	if doc.inFootnote {
		doc.footnoteRelationID++
		writeRelationship(&doc.footnotesRels, doc.footnoteRelationID, kind, target, external)
		return doc.footnoteRelationID
	}
	return doc.relationshipMain(kind, target, external)
}

func (doc *document) relationshipMain(kind, target string, external bool) int {
	doc.relationID++
	writeRelationship(&doc.rels, doc.relationID, kind, target, external)
	return doc.relationID
}
