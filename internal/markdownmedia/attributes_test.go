package markdownmedia

import (
	"strings"
	"testing"
)

func TestHTMLImageReferencesSkipInertContainersAndCode(t *testing.T) {
	source := `Before <img src="safe.png"> <script>text<img src="script.png">"<style>"</script> <style><img src="style.png"></style> <svg><svg></svg><img src="foreign.png"></svg> <img src="after.png">` + "\n\n```html\n<img src=\"code.png\">\n```\n"
	refs := ImageReferences([]byte(source))
	if len(refs) != 2 || refs[0].Destination != "safe.png" || refs[1].Destination != "after.png" {
		t.Fatalf("inert HTML or code became media: %+v", refs)
	}
}

func TestImageAttributesPatchOnlyTargetAndPreserveReferenceMetadata(t *testing.T) {
	for _, image := range []string{
		`![中文 & alt](<assets/a b.png> 'title "quoted" &amp; more')`,
		`![中文 & alt][shared]`,
		`<img src="assets/a b.png" alt="中文 &amp; alt" title="title &quot;quoted&quot; &amp; more" class="photo">`,
	} {
		source := "\ufeffbefore\r\n\r\n" + image + "\r\n\r\nafter\n\n[shared]: <assets/a b.png> 'title \"quoted\" &amp; more'\r\n"
		refs := ImageReferences([]byte(source))
		if len(refs) != 1 {
			t.Fatalf("%s refs=%+v", image, refs)
		}
		patch, err := refs[0].SetAttributes(source, ImageAttrs{WidthPx: 280, Align: "right"})
		if err != nil {
			t.Fatal(err)
		}
		result := source[:patch.Start] + patch.Text + source[patch.End:]
		if source[:refs[0].Start] != result[:patch.Start] || !strings.HasSuffix(result, source[refs[0].End:]) || !strings.Contains(result, `[shared]: <assets/a b.png> 'title "quoted" &amp; more'`) {
			t.Fatal("changing one image rewrote neighboring bytes or a shared reference definition")
		}
		updated := ImageReferences([]byte(result))
		if len(updated) != 1 || updated[0].Destination != "assets/a b.png" || updated[0].Alt != "中文 & alt" || updated[0].Title != `title "quoted" & more` || updated[0].Attributes(result) != (ImageAttrs{WidthPx: 280, Align: "right"}) {
			t.Fatalf("image metadata lost after patch: %+v\n%s", updated, result)
		}
		if refs[0].HTML && !strings.Contains(result, `class="photo"`) {
			t.Fatal("existing safe HTML attributes were discarded")
		}
	}
}

func TestImageAttributesKeepLegacyWidthsAndExcludeCodeOrUnsafeHTML(t *testing.T) {
	source := "![caption](a.png \"original markstack-width=50%\")\n\n`<img src=\"code.png\">`\n\n```html\n<img src=\"fenced.png\">\n```\n\n<img src=\"bad.png\" onerror=\"run()\">\n"
	refs := ImageReferences([]byte(source))
	if len(refs) != 1 || refs[0].Attributes(source).WidthPercent != 50 {
		t.Fatalf("legacy or source-only image handling changed: %+v", refs)
	}
	legacy := refs[0].Attributes(source)
	if !legacy.LegacyWidth || legacy.DisplayWidth(320, 800) != 160 {
		t.Fatal("legacy title width was interpreted as a percentage of the output column")
	}
	legacy.Align = "right"
	kept, err := refs[0].SetAttributes(source, legacy)
	if err != nil {
		t.Fatal(err)
	}
	keptSource := source[:kept.Start] + kept.Text + source[kept.End:]
	if attrs := ImageReferences([]byte(keptSource))[0].Attributes(keptSource); attrs.DisplayWidth(320, 800) != 160 || !attrs.LegacyWidth {
		t.Fatal("changing alignment altered the existing natural image scale")
	}
	patch, err := refs[0].SetAttributes(source, ImageAttrs{Align: "center"})
	if err != nil {
		t.Fatal(err)
	}
	result := source[:patch.Start] + patch.Text + source[patch.End:]
	updated := ImageReferences([]byte(result))[0]
	if updated.Title != "original" || updated.Attributes(result).WidthPx != 0 || updated.Attributes(result).WidthPercent != 0 || updated.Attributes(result).Align != "center" {
		t.Fatalf("auto width retained old width metadata: %+v %s", updated, result)
	}
	for _, attrs := range []ImageAttrs{{WidthPx: 1}, {WidthPx: 5000}, {WidthPx: 280, WidthPercent: 50}, {Align: "javascript:run()"}} {
		if _, err := updated.SetAttributes(result, attrs); err == nil {
			t.Fatalf("unsupported attributes accepted: %+v", attrs)
		}
	}
}
