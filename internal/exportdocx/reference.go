package exportdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var ErrReference = errors.New("invalid DOCX reference document")

func ValidateReference(data []byte) error {
	_, err := readReference(data, renderStyles(nil))
	return err
}

// Only Word style definitions and page geometry cross this boundary. The
// reference's document body, relationships, fields and macros stay private.
type reference struct {
	normal                                                         Preview
	styles                                                         string
	paragraphs                                                     map[string]string
	characters                                                     map[string]string
	table                                                          string
	pageW, pageH, top, bottom, left, right, header, footer, gutter int
}

func readReference(data []byte, defaults string) (*reference, error) {
	if len(data) == 0 || len(data) > 32<<20 {
		return nil, ErrReference
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) > 4096 {
		return nil, ErrReference
	}
	parts := map[string][]byte{}
	for _, file := range archive.File {
		if file.Name != "word/styles.xml" && file.Name != "word/document.xml" {
			continue
		}
		const limit = 8 << 20
		if file.UncompressedSize64 > limit || parts[file.Name] != nil {
			return nil, ErrReference
		}
		stream, err := file.Open()
		if err != nil {
			return nil, ErrReference
		}
		part, err := io.ReadAll(io.LimitReader(stream, limit+1))
		stream.Close()
		if err != nil || len(part) > limit {
			return nil, ErrReference
		}
		parts[file.Name] = part
	}
	r := &reference{paragraphs: make(map[string]string), characters: make(map[string]string), pageW: 11906, pageH: 16838, left: 1800, right: 1800, top: 1440, bottom: 1440, header: 720, footer: 720}
	if err := r.page(parts["word/document.xml"]); err != nil {
		return nil, err
	}
	if err := r.importStyles(parts["word/styles.xml"], defaults); err != nil {
		return nil, err
	}
	return r, nil
}

func wordAttr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Space == wordNS && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (r *reference) page(data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	var path []string
	root := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrReference
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if len(path) == 0 {
				if root || e.Name.Space != wordNS || e.Name.Local != "document" {
					return ErrReference
				}
				root = true
			}
			if len(path) > 128 {
				return ErrReference
			}
			path = append(path, e.Name.Local)
			if e.Name.Space != wordNS || len(path) < 2 {
				continue
			}
			parent := path[len(path)-2]
			if e.Name.Local == "tblStyle" && parent == "tblPr" && r.table == "" {
				r.table = wordAttr(e, "val")
			}
			// A nested sectPr under sectPrChange describes historical margins.
			if len(path) != 4 || path[1] != "body" || parent != "sectPr" {
				continue
			}
			var fields map[string]*int
			switch e.Name.Local {
			case "pgSz":
				fields = map[string]*int{"w": &r.pageW, "h": &r.pageH}
			case "pgMar":
				fields = map[string]*int{"left": &r.left, "right": &r.right, "top": &r.top, "bottom": &r.bottom, "header": &r.header, "footer": &r.footer, "gutter": &r.gutter}
			}
			for name, target := range fields {
				if v := wordAttr(e, name); v != "" {
					value, err := strconv.Atoi(v)
					if err != nil || value < 0 || value > 31680 {
						return ErrReference
					}
					*target = value
				}
			}
		case xml.EndElement:
			path = path[:len(path)-1]
		}
	}
	if !root || r.pageW-r.left-r.right-r.gutter < 720 || r.pageH-r.top-r.bottom < 720 {
		return ErrReference
	}
	return nil
}

func (r *reference) writeSection(out *limitedBuffer, footerRelID int) {
	landscape := ""
	if r.pageW > r.pageH {
		landscape = ` w:orient="landscape"`
	}
	footerRef := ""
	if footerRelID > 0 {
		footerRef = fmt.Sprintf(`<w:footerReference w:type="default" r:id="rId%d"/>`, footerRelID)
	}
	fmt.Fprintf(out, `<w:sectPr>%s<w:pgSz w:w="%d" w:h="%d"%s/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="%d"/></w:sectPr>`, footerRef, r.pageW, r.pageH, landscape, r.top, r.right, r.bottom, r.left, r.header, r.footer, r.gutter)
}

func (r *reference) importStyles(data []byte, defaults string) error {
	var out bytes.Buffer
	out.WriteString(xml.Header + `<w:styles xmlns:w="` + wordNS + `">`)
	enc := xml.NewEncoder(&out)
	ids := map[string]string{}
	hasDefaults := false
	for pass, raw := range [][]byte{data, []byte(defaults)} {
		d := xml.NewDecoder(bytes.NewReader(raw))
		root := false
		depth := 0
		var style, kind string
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return ErrReference
			}
			switch e := tok.(type) {
			case xml.StartElement:
				name := e.Name.Local
				if depth == 0 {
					if root || name != "styles" || e.Name.Space != wordNS {
						return ErrReference
					}
					root = true
					depth++
					continue
				}
				if depth > 64 {
					return ErrReference
				}
				// Only the reference may supply document defaults. Its list IDs
				// do not refer to the numbering definitions generated for this export.
				if e.Name.Space != wordNS || depth == 1 && name != "style" && (pass != 0 || name != "docDefaults") || excludedStyleElement(name) {
					if d.Skip() != nil {
						return ErrReference
					}
					continue
				}
				if depth == 1 && name == "docDefaults" {
					if hasDefaults || len(ids) > 0 {
						return ErrReference
					}
					hasDefaults = true
				}
				if depth == 1 && name == "style" {
					style, kind = wordAttr(e, "styleId"), wordAttr(e, "type")
					if style == "" || len(style) > 256 || len(ids) > 8192 {
						return ErrReference
					}
					if _, ok := ids[style]; ok || pass == 1 && (r.paragraphs[style] != "" || r.characters[style] != "") {
						if pass == 0 || d.Skip() != nil {
							return ErrReference
						}
						continue
					}
					ids[style] = kind
					if pass == 0 && kind == "paragraph" && wordAttr(e, "default") == "1" {
						r.paragraphs["Normal"] = style
					}
				}
				if pass == 0 && depth == 2 && name == "name" {
					label := strings.ToLower(strings.ReplaceAll(wordAttr(e, "val"), " ", ""))
					switch kind {
					case "paragraph":
						if label == "normal" || label == "正文" {
							r.paragraphs["Normal"] = style
						}
						if label == "footnotetext" || label == "脚注文本" || label == "腳註文字" {
							r.paragraphs["FootnoteText"] = style
						}
						for level := 1; level <= 6; level++ {
							n := strconv.Itoa(level)
							if label == "heading"+n || label == "标题"+n || label == "標題"+n {
								r.paragraphs["Heading"+n] = style
							}
						}
					case "character":
						if label == "footnotereference" || label == "脚注引用" || label == "腳註參照" {
							r.characters["FootnoteReference"] = style
						}
					}
				}
				if pass == 0 && depth == 3 && kind == "paragraph" && style == r.paragraphs["Normal"] {
					switch name {
					case "rFonts":
						r.normal.Font = wordAttr(e, "eastAsia")
						if r.normal.Font == "" {
							r.normal.Font = wordAttr(e, "ascii")
						}
					case "sz":
						r.normal.BodySize, _ = strconv.Atoi(wordAttr(e, "val"))
					case "color":
						r.normal.Ink = wordAttr(e, "val")
					case "spacing":
						if rule := wordAttr(e, "lineRule"); rule == "" || rule == "auto" {
							r.normal.LineSpacing, _ = strconv.Atoi(wordAttr(e, "line"))
						}
					}
				}
				clean := xml.StartElement{Name: xml.Name{Local: "w:" + name}}
				for _, a := range e.Attr {
					if a.Name.Space != wordNS {
						continue
					}
					if pass == 1 && a.Name.Local == "default" && r.paragraphs["Normal"] != "" {
						continue
					}
					if pass == 1 && (name == "basedOn" || name == "next") && a.Value == "Normal" && r.paragraphs["Normal"] != "" {
						a.Value = r.paragraphs["Normal"]
					}
					a.Name = xml.Name{Local: "w:" + a.Name.Local}
					clean.Attr = append(clean.Attr, a)
				}
				if err := enc.EncodeToken(clean); err != nil {
					return ErrReference
				}
				depth++
			case xml.EndElement:
				depth--
				if depth > 0 {
					if err := enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: "w:" + e.Name.Local}}); err != nil {
						return ErrReference
					}
				}
			}
		}
		if !root || len(ids) == 0 {
			return ErrReference
		}
	}
	if err := enc.Flush(); err != nil {
		return ErrReference
	}
	out.WriteString("</w:styles>")
	r.styles = out.String()
	// Blank Word files also define borderless table styles. Only apply
	// one when a table in the reference actually selects it.
	if ids[r.table] != "table" {
		r.table = ""
	}
	return nil
}

func excludedStyleElement(name string) bool {
	switch name {
	case "p", "r", "t", "instrText", "object", "fldSimple", "pict", "altChunk", "numPr":
		return true
	}
	return false
}
