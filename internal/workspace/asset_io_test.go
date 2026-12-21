package workspace

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type partialErrorReader struct {
	r         io.Reader
	remaining int
	err       error
}

type rewriteDuringReadReader struct {
	r       io.Reader
	path    string
	data    []byte
	rewrote bool
}

func (r *rewriteDuringReadReader) Read(buf []byte) (int, error) {
	if !r.rewrote {
		r.rewrote = true
		file, err := os.OpenFile(r.path, os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return 0, err
		}
		if _, err := file.Write(r.data); err != nil {
			file.Close()
			return 0, err
		}
		if err := file.Close(); err != nil {
			return 0, err
		}
	}
	return r.r.Read(buf)
}

func TestReadAssetRejectsInPlaceRewriteDuringRead(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(dir, "note.md")
	imagePath := filepath.Join(dir, "assets", "a.png")
	if err := os.MkdirAll(filepath.Dir(imagePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docPath, []byte("note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := []byte("{{SECRET_first_payload}}")
	if err := os.WriteFile(imagePath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	testAssetReadWrapper = func(r io.Reader) io.Reader {
		return &rewriteDuringReadReader{r: r, path: imagePath, data: []byte("short")}
	}
	t.Cleanup(func() { testAssetReadWrapper = nil })
	if _, _, err := ReadAssetWithPath(dir, docPath, docPath, "assets/a.png"); !errors.Is(err, ErrAssetChanged) {
		t.Fatalf("in-place rewrite during read error = %v, want %v", err, ErrAssetChanged)
	}
}

func (p *partialErrorReader) Read(buf []byte) (int, error) {
	if p.remaining <= 0 {
		return 0, p.err
	}
	if len(buf) > p.remaining {
		buf = buf[:p.remaining]
	}
	n, err := p.r.Read(buf)
	p.remaining -= n
	if p.remaining <= 0 && err == nil {
		err = p.err
	}
	return n, err
}

func TestProbeAssetsWithPathMatchesPerReferenceProbes(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(dir, "note.md")
	if err := os.WriteFile(docPath, []byte("note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.png", "b.png"} {
		path := filepath.Join(dir, "assets", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{{SECRET_9n2q8d4z}}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A sibling of the workspace root stays reachable as a relative spelling
	// but must remain outside the document boundary.
	outside := filepath.Join(filepath.Dir(dir), "outside.png")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := CanonicalLocation(docPath)
	if err != nil {
		t.Fatal(err)
	}
	relatives := []string{"assets/a.png", "assets/b.png", "assets/missing.png", "../outside.png", "bad\x01.png", ""}

	probes := 0
	AssetIOHook = func(probeOpen, contentRead bool, bytesRead int) {
		if probeOpen {
			probes++
		}
		if contentRead {
			t.Fatalf("batch probe read content: %d bytes", bytesRead)
		}
	}
	t.Cleanup(func() { AssetIOHook = nil })

	batch := ProbeAssetsWithPath(dir, docPath, saved, relatives)
	if probes != 2 {
		t.Fatalf("batch probe opens = %d, want 2", probes)
	}
	for i, relative := range relatives {
		wantPath, wantErr := ProbeAssetWithPath(dir, docPath, saved, relative)
		if (batch[i].Err != nil) != (wantErr != nil) {
			t.Fatalf("%q: batch err = %v, want %v", relative, batch[i].Err, wantErr)
		}
		if wantErr != nil {
			continue
		}
		if batch[i].Resolved != wantPath {
			t.Fatalf("%q: resolved = %q, want %q", relative, batch[i].Resolved, wantPath)
		}
		if batch[i].Info == nil || !batch[i].Info.Mode().IsRegular() || batch[i].Info.Size() != int64(len("{{SECRET_9n2q8d4z}}")) {
			t.Fatalf("%q: info = %+v, want regular stat of the asset", relative, batch[i].Info)
		}
	}
}

func TestAssetIOHookCountsProbesAndPartialReadErrors(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "note.md")
	imagePath := filepath.Join(dir, "assets", "a.png")
	if err := os.MkdirAll(filepath.Dir(imagePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docPath, []byte("note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := []byte("0123456789abcdef")
	if err := os.WriteFile(imagePath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := CanonicalLocation(docPath)
	if err != nil {
		t.Fatal(err)
	}
	rootDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	docPath = filepath.Join(rootDir, "note.md")
	saved = filepath.Join(rootDir, "note.md")

	type event struct {
		probe, content bool
		bytes          int
	}
	var events []event
	AssetIOHook = func(probe, content bool, bytesRead int) {
		events = append(events, event{probe: probe, content: content, bytes: bytesRead})
	}
	t.Cleanup(func() { AssetIOHook = nil })

	probed, err := ProbeAssetWithPath(rootDir, docPath, saved, "assets/a.png")
	if err != nil || probed == "" {
		t.Fatalf("probe failed: resolved=%q err=%v", probed, err)
	}
	if len(events) != 1 || !events[0].probe || events[0].content || events[0].bytes != 0 {
		t.Fatalf("probe events = %+v, want one zero-byte probe", events)
	}
	events = nil
	data, resolved, err := ReadAssetWithPath(rootDir, docPath, saved, "assets/a.png")
	if err != nil || string(data) != string(payload) || resolved == "" {
		t.Fatalf("read failed: resolved=%q data=%q err=%v", resolved, data, err)
	}
	if len(events) != 1 || events[0].probe || !events[0].content || events[0].bytes != len(payload) {
		t.Fatalf("read events = %+v, want one %d-byte content read", events, len(payload))
	}

	events = nil
	injected := errors.New("injected read failure")
	testAssetReadWrapper = func(r io.Reader) io.Reader {
		return &partialErrorReader{r: r, remaining: 5, err: injected}
	}
	t.Cleanup(func() { testAssetReadWrapper = nil })
	data, _, err = ReadAssetWithPath(rootDir, docPath, saved, "assets/a.png")
	if !errors.Is(err, injected) {
		t.Fatalf("partial read error = %v, want %v", err, injected)
	}
	if string(data) != "" {
		t.Fatalf("partial read returned %q, want no data", data)
	}
	if len(events) != 1 || events[0].probe || !events[0].content || events[0].bytes != 5 {
		t.Fatalf("partial read events = %+v, want one 5-byte content read", events)
	}
}
