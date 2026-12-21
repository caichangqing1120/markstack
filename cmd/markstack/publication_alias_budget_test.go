package main

import (
	"context"
	"errors"
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/publication"
	"markstack/internal/workspace"
)

func TestPublicationCorruptEscapedImageCannotEnterFrozenBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	source := "![bad](assets/bad%20file.png)\n\n![good](assets/good.png)\n"
	good := h100SizedPNG(t, color.RGBA{R: 120, A: 255}, 18, 14, 512)
	h100Write(t, path, []byte(source))
	h100Write(t, filepath.Join(root, "assets", "bad file.png"), []byte(strings.Repeat("x", 2048)))
	h100Write(t, filepath.Join(root, "assets", "good.png"), good)
	h100SetImageBudget(t, len(good))
	request := h100Request(root, path, nil, source, publication.DOCX, "")
	out, err := request.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache == nil || out.irCache.retainedBytes != len(good) {
		t.Fatal("undecodable URL alias displaced the valid image from the DOCX cache")
	}
	if _, exists := out.irCache.loadBytes["assets/bad file.png"]; exists {
		t.Fatal("cached undecodable bytes through the decoded alias")
	}
	h100AssertImage(t, "valid image beside corrupt alias", out, good)
}

func TestPublicationRemoteAliasDoesNotPinOverBudgetPayload(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	source := "![remote](https://example.org/test.png)\n"
	h100Write(t, path, []byte(source))
	img := h100SizedPNG(t, color.RGBA{G: 120, A: 255}, 18, 14, 512)
	h100SetImageBudget(t, len(img)-1)
	request := h100Request(root, path, nil, source, publication.PDF, "")
	remote := &h100RemoteState{}
	remote.set(img)
	request.cached, request.remoteMeta = remote.cached, remote.remoteMeta
	out, err := request.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if out.irCache != nil {
		t.Fatal("over-budget remote image entered the frozen cache")
	}
	if remote.calls != 2 {
		t.Fatalf("remote image reads = %d, want one for alias generation and one on demand", remote.calls)
	}
	h100AssertImage(t, "transient remote alias", out, img)
}

func TestTransientAliasCannotSubstituteChangedImage(t *testing.T) {
	source := []byte("![remote](https://example.org/image.png)\n")
	original := h100PNG(t, color.RGBA{R: 200, A: 255}, 2, 4)
	state := &h100RemoteState{}
	state.set(original)
	budget := &publicationImageBudget{limit: 1, charged: make(map[*byte]int)}
	prepared, err := (assetAccess{}).prepareWithLoader(source, nil, state.cached, budget)
	if err != nil || len(prepared.AliasToDest) != 1 || !budget.exceeded {
		t.Fatalf("missing transient alias: %v %v", prepared.AliasToDest, err)
	}
	state.set(h100PNG(t, color.RGBA{G: 200, A: 255}, 2, 4))
	for alias := range prepared.AliasToDest {
		if data, err := prepared.Load(alias); len(data) != 0 || !errors.Is(err, workspace.ErrConflict) {
			t.Fatalf("changed bytes supplied under previous alias: %d bytes, %v", len(data), err)
		}
	}
}
