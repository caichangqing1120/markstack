package exportpng

import (
	"bytes"
	"image/png"
	"testing"
)

func TestRenderShareCardThemesProduceDistinctValid2xPNGs(t *testing.T) {
	source := []byte("# 深度写作笔记\n\n> 保持专注，无损落盘。\n\n```go\nfunc hello() string { return \"MarkStack\" }\n```\n\n$$\\sum_{k=1}^{n} k = \\frac{n(n+1)}{2}$$\n")

	var outputs [3][]byte
	themes := []string{ShareThemePaper, ShareThemeParchment, ShareThemeDark}
	for i, theme := range themes {
		data, err := RenderShareCard(source, nil, ShareCardOptions{
			Theme:      theme,
			Title:      "写作随笔",
			ShowFooter: true,
		})
		if err != nil {
			t.Fatalf("RenderShareCard(%q): %v", theme, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("png.Decode(%q): %v", theme, err)
		}
		if img.Bounds().Dx() != 1640 || img.Bounds().Dy() < 400 {
			t.Fatalf("unexpected share card bounds for %q: %v", theme, img.Bounds())
		}
		outputs[i] = data
	}
	if bytes.Equal(outputs[0], outputs[1]) || bytes.Equal(outputs[0], outputs[2]) || bytes.Equal(outputs[1], outputs[2]) {
		t.Fatal("expected distinct PNG outputs across paper, parchment, and dark themes")
	}
}
