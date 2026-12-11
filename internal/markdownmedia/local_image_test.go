package markdownmedia

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLocalImagePathsAndBoundary(t *testing.T) {
	for _, entry := range []struct{ uri, name string }{
		{"./assets/%E4%B8%AD%E6%96%87%20x.png", "assets/中文 x.png"},
		{"assets/100%25.png", "assets/100%.png"},
		{"assets/a%20b.png", "assets/a%20b.png"},
		{"././assets/pic.png", "assets/pic.png"},
		{"assets/a%5cb.png", "assets/a%5cb.png"},
	} {
		data, name, err := ReadLocalImage(entry.uri, func(name string) ([]byte, error) {
			if name != entry.name {
				return nil, errors.New("missing")
			}
			return []byte("picture"), nil
		})
		if err != nil || string(data) != "picture" || name != entry.name {
			t.Fatalf("%s: %q %q %v", entry.uri, data, name, err)
		}
	}
	for _, uri := range []string{"../a.png", "assets/%2e%2e/%2e%2e/a.png", "%2fsecret.png", "https://host/image.png", "assets/%5cimage.png"} {
		if _, _, err := ReadLocalImage(uri, func(name string) ([]byte, error) {
			if strings.Contains(uri, "%") && name == uri {
				return nil, errors.New("missing literal")
			}
			t.Fatalf("unsafe loader call: %s -> %s", uri, name)
			return nil, nil
		}); err == nil {
			t.Fatalf("accepted %s", uri)
		}
	}
	_, name, err := ReadLocalImage("assets/a%20b.png", func(name string) ([]byte, error) { return []byte(name), nil })
	if err != nil || !strings.Contains(name, "%20") {
		t.Fatal("literal percent filename lost precedence")
	}
}

func TestReadLocalImageLiteralPercentFilesCoexist(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"a%20b.png", "a b.png", "a%5cb.png"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a%20b.png", "a%5cb.png"} {
		data, resolved, err := ReadLocalImage(name, func(candidate string) ([]byte, error) { return os.ReadFile(filepath.Join(directory, candidate)) })
		if err != nil || resolved != name || string(data) != name {
			t.Fatalf("literal file lost: %q %q %v", data, resolved, err)
		}
	}
}
