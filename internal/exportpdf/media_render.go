package exportpdf

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/markdownmedia"
)

func collectImages(node *htmlnode.Node, images *[]*htmlnode.Node) {
	if node.DataAtom == atom.Img {
		*images = append(*images, node)
		return
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		collectImages(child, images)
	}
}

// testBase64DecodeHook, when non-nil, counts legacy data-URI image decoding.
var testBase64DecodeHook func()

func (printer *pageRenderer) prepareImage(node *htmlnode.Node, maxWidth, maxHeight float64) (preparedImage, error) {
	if maxWidth <= 0 || maxHeight <= 0 {
		return preparedImage{}, ErrLayout
	}
	var source, title, width, align, assetID string
	for _, attribute := range node.Attr {
		switch attribute.Key {
		case "src":
			source = attribute.Val
		case "data-ms-asset":
			assetID = attribute.Val
		case "title":
			title = attribute.Val
		case "width":
			width = attribute.Val
		case "align":
			align = attribute.Val
		}
	}
	var attrs markdownmedia.ImageAttrs
	if title != "" || width != "" || align != "" {
		attrs = markdownmedia.ReadAttributes(title, width, align)
	}
	if registered, ok := printer.adam7Images[source]; ok && assetID == "" {
		return registered.fitAttrs(maxWidth, maxHeight, attrs), nil
	}
	var data []byte
	var kind string
	var size image.Point
	if assetID != "" {
		asset, ok := printer.assets[assetID]
		if !ok {
			return preparedImage{}, errors.New("invalid sanitized PDF image")
		}
		data, kind = asset.Data, asset.Format
		if kind == "jpg" {
			kind = "jpeg"
		}
		if asset.Width <= 0 || asset.Height <= 0 || asset.Width > 8192 || asset.Height > 8192 || asset.Width > (24<<20)/asset.Height || kind != "png" && kind != "jpeg" && kind != "gif" || len(data) > 8<<20 {
			return preparedImage{}, errors.New("invalid sanitized PDF image")
		}
		size = image.Pt(asset.Width, asset.Height)
	} else {
		parts := strings.SplitN(source, ",", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "data:image/") || !strings.HasSuffix(parts[0], ";base64") || len(parts[1]) > 12<<20 {
			return preparedImage{}, errors.New("invalid sanitized PDF image")
		}
		if testBase64DecodeHook != nil {
			testBase64DecodeHook()
		}
		decoded, err := base64.StdEncoding.DecodeString(parts[1])
		if err != nil || len(decoded) > 8<<20 {
			return preparedImage{}, errors.New("invalid sanitized PDF image")
		}
		configuration, detected, err := image.DecodeConfig(bytes.NewReader(decoded))
		if err != nil || configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 8192 || configuration.Height > 8192 || configuration.Width > (24<<20)/configuration.Height || detected != "png" && detected != "jpeg" && detected != "gif" {
			return preparedImage{}, errors.New("invalid sanitized PDF image")
		}
		data, kind, size = decoded, detected, image.Pt(configuration.Width, configuration.Height)
	}
	resourceSize := size
	adam7 := kind == "png" && len(data) > pngInterlaceOffset && data[pngInterlaceOffset] == 1
	if kind == "gif" || adam7 {
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return preparedImage{}, err
		}
		if adam7 {
			decoded, err = prepareAdam7Pixels(decoded)
			if err != nil {
				return preparedImage{}, err
			}
		}
		var converted bytes.Buffer
		if err := png.Encode(&converted, decoded); err != nil {
			return preparedImage{}, err
		}
		data, kind = converted.Bytes(), "png"
		resourceSize = decoded.Bounds().Size()
	}
	options := fpdf.ImageOptions{ImageType: strings.ToUpper(kind), ReadDpi: false}
	name, err := printer.images.register(printer.pdf, data, options, resourceSize)
	if err != nil {
		return preparedImage{}, err
	}
	registered := registeredImage{name: name, size: size, options: options}
	if printer.proof != nil {
		printer.proof.Images[name] = data
	}
	if adam7 {
		if printer.adam7Images == nil {
			printer.adam7Images = make(map[string]registeredImage)
		}
		printer.adam7Images[source] = registered
	}
	return registered.fitAttrs(maxWidth, maxHeight, attrs), nil
}

func (registered registeredImage) fit(maxWidth, maxHeight float64) preparedImage {
	return registered.fitAttrs(maxWidth, maxHeight, markdownmedia.ImageAttrs{})
}

func (registered registeredImage) fitAttrs(maxWidth, maxHeight float64, attrs markdownmedia.ImageAttrs) preparedImage {
	width := attrs.DisplayWidth(float64(registered.size.X), maxWidth/.2646) * .2646
	height := width * float64(registered.size.Y) / float64(registered.size.X)
	if height > maxHeight {
		height = maxHeight
		width = height * float64(registered.size.X) / float64(registered.size.Y)
	}
	return preparedImage{name: registered.name, width: width, height: height, options: registered.options, align: attrs.Align}
}

func prepareAdam7Pixels(decoded image.Image) (image.Image, error) {
	switch bitmap := decoded.(type) {
	case *image.NRGBA64:
		if !bitmap.Opaque() {
			return nil, errors.New("Adam7 PNG with 16-bit transparency is not supported in PDF export")
		}
	case *image.Paletted:
		if !bitmap.Opaque() {
			straight := image.NewNRGBA(bitmap.Bounds())
			var palette [256]color.NRGBA
			for index, entry := range bitmap.Palette {
				palette[index] = color.NRGBAModel.Convert(entry).(color.NRGBA)
			}
			for row := bitmap.Rect.Min.Y; row < bitmap.Rect.Max.Y; row++ {
				for column := bitmap.Rect.Min.X; column < bitmap.Rect.Max.X; column++ {
					straight.SetNRGBA(column, row, palette[bitmap.ColorIndexAt(column, row)])
				}
			}
			return straight, nil
		}
	}
	return decoded, nil
}

func (printer *pageRenderer) standaloneImage(node *htmlnode.Node) error {
	printer.figureSeq++
	var captionFlow *inlineFlow
	var captionH float64
	if printer.autoCaptionNumbers {
		var err error
		captionText := printer.formatCaption("figure", printer.figureSeq, imageCaptionText(node))
		captionFlow, captionH, err = printer.prepareCaption(captionText)
		if err != nil {
			return err
		}
	}
	return printer.renderImage(node, captionFlow, captionH)
}

func (printer *pageRenderer) image(node *htmlnode.Node) error {
	return printer.renderImage(node, nil, 0)
}

func (printer *pageRenderer) renderImage(node *htmlnode.Node, captionFlow *inlineFlow, captionH float64) error {
	captionExtra := 0.0
	if captionFlow != nil && captionH > 0 {
		captionExtra = captionH + 1.5
	}
	prepared := printer.headingImage
	if node == printer.headingFigure {
		// Reuse the measured image, preserving its aspect ratio and alignment.
		height := printer.figureHeight(node, prepared.height, 4+printer.captionSpace+captionExtra)
		if height < prepared.height {
			prepared.width *= height / prepared.height
			prepared.height = height
		}
	} else {
		var err error
		prepared, err = printer.prepareImage(node, printer.contentWidth(), max(10.0, printer.height()-4-captionExtra))
		if err != nil {
			return err
		}
	}
	if prepared.height+captionExtra > printer.bottom()-printer.pdf.GetY()-4 {
		printer.pdf.AddPage()
	}
	printer.placeImage(prepared, prepared.alignedX(printer.contentX(), printer.contentWidth()), printer.pdf.GetY())
	if captionFlow != nil {
		printer.pdf.SetY(printer.pdf.GetY() + prepared.height + 1.5)
		printer.drawCaption(captionFlow, 3)
		return printer.pdf.Error()
	}
	printer.pdf.SetY(printer.pdf.GetY() + prepared.height + 4)
	return printer.pdf.Error()
}
