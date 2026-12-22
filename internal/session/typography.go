package session

func (p *Preferences) UISize(size float32) float32 {
	if sizePx := p.UIZoom; sizePx != 0 {
		return size * float32(sizePx) / DefaultUISize
	}
	switch p.UITextSize {
	case "small":
		return size * 0.92
	case "large":
		return size * 1.12
	default:
		return size
	}
}

func (p *Preferences) BodyLineHeight(size float32) float32 {
	switch p.LineSpacing {
	case "compact":
		return size * 1.45
	case "relaxed":
		return size * 1.85
	}
	if p.ReadingTheme == "academic" {
		return size * (29.0 / 16)
	}
	return size * (26.0 / 16)
}

func (p *Preferences) CodeFontSize() float32 {
	if p.CodeSize != 0 {
		return float32(p.CodeSize)
	}
	return float32(p.ReadingSize) - 1
}

func (p *Preferences) TabWidth() int {
	if p.CodeTabSize == 2 {
		return 2
	}
	return 4
}

// AppearanceChoice preserves the active window's fallback on legacy profiles.
func (p *Preferences) AppearanceChoice(dark bool) string {
	switch p.AppearanceMode {
	case "light", "dark", "system":
		return p.AppearanceMode
	}
	if dark {
		return "dark"
	}
	return "light"
}
