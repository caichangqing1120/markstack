package publication

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestExperiencePreflightOffline(t *testing.T) {
	src := []byte("# 标题\r\n\r\n![本地](./.imgs/a.png) ![损坏](bad.png) ![缺图](missing.png) ![远程](https://example.org/a.png)\r\n\r\n[好](#标题) [坏](#没有) [附件](a.md)\r\n\r\n- [ ] TODO 稿件，，检查[^x]\r\n\r\n[^b]: 注释\r\n[^b]: 重复\r\n")
	original := bytes.Clone(src)
	checks := Options{
		Target: WeChat,
		Image: func(name string) error {
			switch name {
			case "./.imgs/a.png":
				return nil
			case "missing.png":
				return os.ErrNotExist
			case "bad.png":
				return errors.New("unsupported")
			default:
				t.Fatalf("unexpected lookup %q", name)
				return nil
			}
		},
		Link: func(link string) bool { return link == "#标题" },
	}
	report, err := Check(context.Background(), src, checks)
	if err != nil || !bytes.Equal(src, original) {
		t.Fatalf("check changed document or failed: %v", err)
	}
	expected := map[string]int{"pending": 1, "image": 1, "missing": 1, "remote": 1, "link": 2, "task": 1, "placeholder": 1, "punctuation": 1, "footnote": 2}
	for _, issue := range report {
		expected[issue.Kind]--
		if issue.Start < 0 || issue.End <= issue.Start || issue.End > len(src) || issue.Line < 1 || issue.ZH == "" || issue.EN == "" {
			t.Errorf("bad location or text %+v", issue)
		}
		if issue.Kind == "punctuation" && (string(src[issue.Start:issue.End]) != "，，" || issue.Replacement != "，") {
			t.Errorf("wrong edit: %+v", issue)
		}
		if issue.Kind == "remote" && issue.Severity != Info {
			t.Errorf("external image marked broken: %+v", issue)
		}
	}
	for kind, n := range expected {
		if n != 0 {
			t.Errorf("unmatched count %q = %d; %+v", kind, n, report)
		}
	}
}

func TestExperiencePreflightTechnicalAndProtected(t *testing.T) {
	src := []byte("---\ntitle: TODO\n---\n\n`TODO，，[^abc]` [TODO，，](https://example.org) $x$\n\n<span>TODO，，</span>\n\n~~~go\nTODO，，[^n]\n~~~\n\n```mermaid\nnot-a-diagram\n```\n\n$\\frac{1}$\n\n```go\n" + strings.Repeat("A", 120))
	report, err := Check(context.Background(), src, Options{Target: PDF})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, i := range report {
		seen[i.Kind]++
	}
	for _, name := range []string{"diagram", "math", "fence", "wide-code"} {
		if seen[name] != 1 {
			t.Errorf("want one %s: %+v", name, report)
		}
	}
	if seen["placeholder"]+seen["punctuation"]+seen["footnote"] != 0 {
		t.Errorf("checked protected text: %+v", report)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Check(ctx, src, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel=%v", err)
	}
}

func TestExperiencePreflightChannelsAndCap(t *testing.T) {
	src := []byte("<details><summary>标题</summary>内容</details>\n\n|a|b|c|d|e|f|g|h|i|\n|-|-|-|-|-|-|-|-|-|\n|1|2|3|4|5|6|7|8|9|\n\n" + strings.Repeat("TODO\n\n", 1000))
	report, err := Check(context.Background(), src, Options{Target: Zhihu})
	if err != nil || len(report) > MaxIssues+1 {
		t.Fatalf("issues=%d err=%v", len(report), err)
	}
	kinds := map[string]bool{}
	for _, i := range report {
		kinds[i.Kind] = true
	}
	if !kinds["channel"] || !kinds["wide-table"] || !kinds["truncated"] {
		t.Fatalf("%v", kinds)
	}
}

func TestPreflightChannelIgnoresHTMLCodeExamples(t *testing.T) {
	src := []byte("用 `<details>` 示例。\n\n<details>正文</details>\n")
	issues, err := Check(context.Background(), src, Options{Target: WeChat})
	if err != nil || len(issues) != 1 || issues[0].Kind != "channel" || issues[0].Line != 3 {
		t.Fatalf("code treated as HTML: %+v %v", issues, err)
	}
}

func TestPreflightChannelIgnoresFencedHTMLExamples(t *testing.T) {
	for _, code := range []string{
		"~~~html\n<details>example</details>\n~~~",
		"> ~~~html\n> <details>example</details>\n> ~~~",
		"- example\n\n  ~~~html\n  <details>example</details>\n  ~~~",
	} {
		for _, target := range []Target{WeChat, Zhihu} {
			report, err := Check(context.Background(), []byte(code+"\n\n<details>正文</details>\n"), Options{Target: target})
			if err != nil || len(report) != 1 || report[0].Kind != "channel" || report[0].Start != len(code)+2 {
				t.Errorf("%s treated code as HTML in %q: %+v %v", target, code, report, err)
			}
		}
	}
}

func TestImagePreflightDistinguishesFileURIFromRemoteHosts(t *testing.T) {
	src := []byte("![a](ftp://example.org/a.png) ![b](//example.org/b.png) ![c](file://localhost/c.png)")
	var calls []string
	report, err := Check(t.Context(), src, Options{Image: func(dest string) error { calls = append(calls, dest); return nil }})
	if err != nil || len(calls) != 1 || calls[0] != "file://localhost/c.png" || len(report) != 2 || report[0].Kind != "remote" || report[1].Kind != "remote" {
		t.Fatal(calls, report, err)
	}
}

func TestPreflightDistinguishesFootnotesFromFileLinks(t *testing.T) {
	for _, target := range []Target{HTML, DOCX, PDF, WeChat, Zhihu} {
		t.Run(string(target), func(t *testing.T) {
			src := []byte("已定义[^1] 未定义[^缺] [^普通](missing.md) [普通][file]\r\n\r\n[^1]: 这里是脚注内容。\r\n\r\n[file]: other.md\r\n")
			var checked []string
			issues, err := Check(context.Background(), src, Options{Target: target, Link: func(dest string) bool {
				checked = append(checked, dest)
				return false
			}})
			if err != nil {
				t.Fatal(err)
			}
			if len(checked) != 2 || checked[0] != "missing.md" || checked[1] != "other.md" {
				t.Errorf("unexpected filesystem lookups for footnotes: %q", checked)
			}
			found := map[string]string{}
			for _, issue := range issues {
				if issue.Kind == "link" || issue.Kind == "footnote" {
					found[string(src[issue.Start:issue.End])] = issue.Kind
				}
			}
			if len(found) != 3 || found["[^缺]"] != "footnote" || found["[^普通](missing.md)"] != "link" || found["[普通][file]"] != "link" {
				t.Fatalf("incorrect findings at source ranges: %v", found)
			}
		})
	}
}
