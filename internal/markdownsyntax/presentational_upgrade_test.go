package markdownsyntax

import (
	"strings"
	"testing"
)

func TestPresentationalHTMLFigureDefinitionsAndInertMedia(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`<figure><img src="assets/figure.png" alt="图"><figcaption>图注 <strong>重点</strong></figcaption></figure>`, []string{"assets/figure.png", "图注", "重点"}},
		{`<section><dl><dt>术语</dt><dd>释义 <em>说明</em></dd><dt>另一个</dt><dd>第二条</dd></dl></section>`, []string{"**术语**", "释义", "第二条"}},
		{`<div><video controls src="clip.mp4"><source src="clip.webm"></video><audio src="voice.mp3"></audio></div>`, []string{"Video", "clip.mp4", "Audio", "voice.mp3"}},
		{`<iframe src="https://example.com/embed" title="演示"></iframe>`, []string{"Frame", "演示"}},
	} {
		_, body, ok := ParseAlignedHTMLBlock(tc.raw)
		if !ok {
			t.Fatalf("safe HTML has no native projection: %s", tc.raw)
		}
		for _, value := range tc.want {
			if !strings.Contains(body, value) {
				t.Fatalf("body=%q missing %q", body, value)
			}
		}
		if strings.Contains(body, "<video") || strings.Contains(body, "<iframe") {
			t.Fatalf("active HTML escaped into the preview: %q", body)
		}
	}
}

func TestPresentationalHTMLUnknownUnsafeAndAmbiguousKeepRawFallback(t *testing.T) {
	for _, raw := range []string{
		`<figure><img src="p.png" onerror="run()"></figure>`,
		`<div><video src="javascript:run()"></video></div>`,
		`<iframe src="https://example.com"><script>run()</script></iframe>`,
		`<figure><unknown>opaque</unknown></figure>`,
		`<figure><figcaption>unclosed</figure>`,
		`<picture><source srcset="dark.png NaNx"><img src="fallback.png"></picture>`,
		`<picture><source srcset="dark.png +Infx"><img src="fallback.png"></picture>`,
		`<figure><a href="java&#10;script:run()">label</a></figure>`,
		`<figure><img src="data:image/svg+xml,active"></figure>`,
	} {
		if _, _, ok := ParseAlignedHTMLBlock(raw); ok {
			t.Fatalf("ambiguous/unsafe HTML was projected: %s", raw)
		}
	}
}

func TestPresentationalHTMLPictureChoosesThemeWithoutChangingInput(t *testing.T) {
	const raw = `<figure><picture><source media="(prefers-color-scheme: dark)" srcset="assets/dark.png 1x, assets/dark@2x.png 2x"><source media="(prefers-color-scheme: light)" srcset="assets/light.png 600w"><img src="assets/fallback.png" alt="架构"></picture><figcaption>说明</figcaption></figure>`
	for _, dark := range []bool{false, true} {
		_, body, ok := ParseAlignedHTMLBlockForTheme(raw, dark)
		want, absent := "assets/light.png", "assets/dark.png"
		if dark {
			want, absent = absent, want
		}
		if !ok || !strings.Contains(body, want) || strings.Contains(body, absent) || strings.Contains(body, "fallback.png") || strings.Contains(body, "dark@2x") {
			t.Fatalf("dark=%v theme source was not selected: %q, %v", dark, body, ok)
		}
	}
}
