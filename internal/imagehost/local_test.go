package imagehost

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMediaNamingAndLocalAssetLayout(t *testing.T) {
	document := filepath.Join(t.TempDir(), "中文 文档.md")
	when := time.Date(2026, 12, 10, 14, 30, 45, 123000000, time.FixedZone("CST", 8*3600))
	for _, layout := range []LocalLayout{LayoutAssets, LayoutDocument, LayoutDated, LayoutCustom} {
		for _, naming := range []MediaNaming{NamingHash, NamingDateHash, NamingUUID, NamingOriginal, NamingTimestamp, NamingDocument} {
			cfg := LocalConfig{Layout: layout, Naming: naming, CustomDirectory: "pictures/中文 图"}
			target, err := cfg.Target(document, "hello world.png", []byte("bytes"), when)
			if err != nil {
				t.Fatalf("%s/%s: %v", layout, naming, err)
			}
			if !strings.HasSuffix(target.Filename, ".png") || strings.ContainsAny(target.Filename, "/\\<>:\"|?*") || !filepath.IsLocal(target.Directory) {
				t.Fatalf("unsafe target: %+v", target)
			}
			if layout == LayoutDocument && target.Directory != "中文 文档.assets" {
				t.Fatalf("doc assets %s", target.Directory)
			}
			if layout == LayoutDated && target.Directory != "assets/2026/12" {
				t.Fatalf("dated assets %s", target.Directory)
			}
			if naming == NamingOriginal && target.Filename != "hello world.png" {
				t.Fatalf("original name %s", target.Filename)
			}
		}
	}
	root := t.TempDir()
	cfg := LocalConfig{Layout: LayoutCustom, CustomDirectory: root}
	if _, err := cfg.Target(document, "photo.png", nil, when); !errors.Is(err, ErrLocalAuthorization) {
		t.Fatalf("absolute root was authorized without selection: %v", err)
	}
	cfg.AuthorizedRoots = []string{root}
	if target, err := cfg.Target(document, "photo.png", nil, when); err != nil || target.AuthorizedRoot != root {
		t.Fatalf("selected root unusable: %+v %v", target, err)
	}
	for _, bad := range []string{"../outside", "file:///private", "a/../../b", "a\\b"} {
		cfg.CustomDirectory = bad
		if _, err := cfg.Target(document, "image.png", nil, when); err == nil {
			t.Fatalf("unsafe custom path accepted: %s", bad)
		}
	}
}
