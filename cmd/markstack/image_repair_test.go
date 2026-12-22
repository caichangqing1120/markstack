package main

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/assetledger"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
)

func testImageURI(name string) string {
	p := filepath.ToSlash(name)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func TestImageFileURIBoundaryAndExport(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	local := filepath.Join(dir, "图 1.png")
	other := canonicalTestDir(t)
	outside := filepath.Join(other, "外部.png")
	for _, p := range []string{local, outside} {
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	doc := s.session.Current()
	uri := testImageURI(local)
	ext := testImageURI(outside)
	for _, bad := range []string{ext, "file://example.org/secret.png", strings.Replace(uri, "file:///", "file:////", 1), uri + "?x=1", uri + "#x", strings.Replace(uri, "%20", "%2F", 1), strings.Replace(uri, "%20", "%5C", 1), strings.Replace(uri, "%20", "/%2e%2e/", 1)} {
		if data, _, err := readDocumentOrVaultAssetWithPath(s, doc, bad); err == nil || len(data) > 0 {
			t.Fatalf("accepted %s", bad)
		}
	}
	s.imageHost.cfg.Local.AuthorizedRoots = []string{other}
	for _, dest := range []string{uri, strings.Replace(uri, "file:///", "file://localhost/", 1), ext} {
		b, _, err := readDocumentOrVaultAssetWithPath(s, doc, dest)
		if err != nil || !bytes.Equal(b, picture) {
			t.Errorf("local URI failed %v", err)
			continue
		}
		src := []byte("![图](" + dest + " \"说明\")")
		projected, load, err := prepareExportMedia(s, doc, src)
		if err != nil || bytes.Contains(projected, []byte("file:")) {
			t.Fatalf("not projected: %s %v", projected, err)
		}
		checkAllMediaFormats(t, projected, load, picture)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(dir, "assets", "keep.png")
	if err := os.WriteFile(saved, picture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ref.md"), []byte("![keep]("+testImageURI(saved)+")"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := markdownmedia.Audit(t.Context(), dir)
	if err != nil || len(report.Referenced) == 0 {
		t.Fatalf("file URI incorrectly marked orphan: %v", err)
	}
}

func TestImageAutoRepairReviewAndUndo(t *testing.T) {
	s, d, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	for _, rel := range []string{"found/图 1.png", "found/ambiguous.png", "second/ambiguous.png", "local.png"} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	uri := testImageURI(filepath.Join(dir, "local.png"))
	original := "开头\r\n![图](old/图%201.png \"题注\")\r\n![再用](old/图%201.png)\r\n![歧义](old/ambiguous.png)\r\n![绝对](" + uri + ")\r\n![在线](https://example.org/remote.png)\r\n\r\n~~~md\r\n![代码](old/图%201.png)\r\n~~~\r\n"
	doc := s.session.Current()
	doc.Replace(original)
	s.mode = editMode
	openDocumentAssets(s)
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, assetControls.At(13))
	a := s.media.manager.documentAssets
	pumpAIUntil(t, d, func() bool { return len(a.changes) > 0 })
	if len(a.changes) != 2 || doc.Text() != original {
		t.Fatalf("unsafe review: %d", len(a.changes))
	}
	clickID(t, d, assetControls.At(4))
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	got := doc.Text()
	if strings.Count(got, "assets/") != 3 || !strings.Contains(got, "题注") || !strings.Contains(got, "old/ambiguous.png") || !strings.Contains(got, "![代码](old/图%201.png)") || !strings.Contains(got, "https://example.org/") || strings.Contains(got, uri) {
		t.Fatal(got)
	}
	if !doc.Editor.Undo() || doc.Text() != original {
		t.Fatal("not one undo unit")
	}
}

func TestImageAutoRepairRevalidatesWholeBatch(t *testing.T) {
	for _, event := range []string{"replacement", "revocation", "duplicate", "restoration", "switch", "conflict", "skip", "cancel"} {
		t.Run(event, func(t *testing.T) {
			s, d, file, picture := imageHostPasteFixture(t)
			dir := filepath.Dir(file)
			other := canonicalTestDir(t)
			put := func(p string, b []byte) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			put(filepath.Join(dir, "images", "a.png"), picture)
			external := filepath.Join(other, "b.png")
			put(external, picture)
			s.imageHost.cfg.Local.AuthorizedRoots = []string{other}
			doc := s.session.Current()
			src := "<img title='内容' src='old/a.png' width='80'>\r\n\r\n![图](old/b.png)\r\n"
			doc.Replace(src)
			s.mode = editMode
			openDocumentAssets(s)
			a := s.media.manager.documentAssets
			if err := a.startImageRepair(s, false); err != nil {
				t.Fatal(err)
			}
			pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
			if len(a.changes) != 2 || a.changes[0].Thumbnail.Width < 1 {
				t.Fatal(a.status)
			}
			switch event {
			case "replacement":
				put(external, append(picture, 0))
			case "revocation":
				s.imageHost.cfg.Local.AuthorizedRoots = nil
			case "duplicate":
				put(filepath.Join(dir, "images", "b.png"), picture)
			case "restoration":
				put(filepath.Join(dir, "old", "b.png"), picture)
			case "switch":
				doc.Replace(src + "changed")
				if err := a.apply(s); err == nil || doc.Text() != src+"changed" {
					t.Fatal("accepted stale document")
				}
				return
			case "conflict":
				put(filepath.Join(dir, a.changes[0].Target), []byte("other"))
			case "skip":
				clickID(t, d, assetControls.At(3))
				clickID(t, d, assetControls.At(14))
			case "cancel":
				clickID(t, d, assetControls.At(5))
				if doc.Text() != src || len(a.changes) > 0 {
					t.Fatal("cancel mutated document")
				}
				return
			}
			clickID(t, d, assetControls.At(4))
			pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
			if event == "skip" {
				if doc.Text() != strings.Replace(src, "old/a.png", a.changes[0].Target, 1) {
					t.Fatal(doc.Text())
				}
				return
			}
			if doc.Text() != src {
				t.Fatal("stale plan written", doc.Text())
			}
			if event != "conflict" && !strings.Contains(a.status, "changed") {
				t.Fatal("missing stale plan warning", a.status)
			}
			if event == "conflict" {
				data, err := os.ReadFile(filepath.Join(dir, markdownmedia.LocalImageAssetPath(picture, ".png")))
				if err != nil || string(data) != "other" {
					t.Fatal("overwrote collision")
				}
			} else if _, err := os.Stat(filepath.Join(dir, "assets")); !os.IsNotExist(err) {
				t.Fatal("wrote partial batch")
			}
		})
	}
}

func TestImageAutoRepairSkipsSymlinkAndHiddenMatches(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	other := canonicalTestDir(t)
	if err := os.MkdirAll(filepath.Join(dir, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, ".ssh", "hidden.png"), filepath.Join(other, "outside.png")} {
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(dir, "alias")); err != nil {
		t.Logf("symlink unavailable, checking hidden and outside roots: %v", err)
	}
	openDocumentAssets(s)
	access := s.media.manager.documentAssets.currentAccess(s)
	for _, rel := range []string{".ssh/hidden.png", "alias/outside.png"} {
		if _, _, _, err := access.Read(testImageURI(filepath.Join(dir, rel))); err == nil {
			t.Fatal("read", rel)
		}
	}
	plan, err := assetledger.PlanRepairs(t.Context(), access, []assetledger.Change{{From: "old/hidden.png"}, {From: "old/outside.png"}}, false)
	if err != nil || len(plan.Changes) > 0 {
		t.Fatal("untrusted candidate", err)
	}
}

func TestImageFileURIPreflightAndMixedEscapes(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Join(filepath.Dir(file), "资料")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "ok.png")
	if err := os.WriteFile(target, picture, 0600); err != nil {
		t.Fatal(err)
	}
	uri := strings.Replace(testImageURI(target), "file:///", "FILE://localhost/", 1)
	s.session.Current().Replace("![图](" + uri + ")\n")
	r, err := newPublicationRequest(s, publication.DefaultSettings(s.preferences), false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.Render(t.Context())
	if err != nil || len(result.Issues) > 0 || len(result.Images) == 0 {
		t.Fatalf("preflight rejected local file: %v %+v", err, result.Issues)
	}
	mixed := strings.Replace(uri, "%E8%B5%84%E6%96%99/ok.png", "资料%2Fok.png", 1)
	if mixed == uri {
		t.Fatal("unrepresentative test")
	}
	if _, _, _, err := r.Access.Read(mixed); err == nil {
		t.Fatal("encoded separator bypassed path policy with raw Unicode")
	}
}

func TestImageAutoRepairPreflightsAllTargets(t *testing.T) {
	s, d, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Dir(file)
	other := append(append([]byte(nil), picture...), 0)
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"one.png": picture, "two.png": other, markdownmedia.LocalImageAssetPath(other, ".png"): []byte("occupied")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	doc := s.session.Current()
	src := "![1](old/one.png)\n![2](old/two.png)\n"
	doc.Replace(src)
	s.mode = editMode
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	if err := a.startImageRepair(s, false); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	if len(a.changes) != 2 {
		t.Fatal("missing review", a.status)
	}
	if err := a.apply(s); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	if doc.Text() != src || !strings.Contains(a.status, "different image") {
		t.Fatal("missing conflict", a.status)
	}
	if _, err := os.Stat(filepath.Join(dir, markdownmedia.LocalImageAssetPath(picture, ".png"))); !os.IsNotExist(err) {
		t.Fatal("first target created before checking second target")
	}
}

func TestImageAutoRepairHealthyReferencesDontConsumeBudget(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Dir(file)
	var links []assetledger.Change
	// Independent links to one small fixture, with a combined logical size over
	// the 128 MiB limit. The normal paths must only be checked for existence.
	p := filepath.Join(dir, "large.png")
	if err := os.WriteFile(p, picture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, 15<<20); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 257; i++ {
		links = append(links, assetledger.Change{From: strings.Repeat("./", i) + "large.png"})
	}
	if err := os.WriteFile(filepath.Join(dir, "lost.png"), picture, 0600); err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(s)
	access := s.media.manager.documentAssets.currentAccess(s)
	for _, count := range []int{9, len(links)} {
		batch := append(links[:count:count], assetledger.Change{From: "old/lost.png"})
		plan, err := assetledger.PlanRepairs(t.Context(), access, batch, false)
		if err != nil || len(plan.Changes) != 1 || plan.Changes[0].From != "old/lost.png" {
			t.Errorf("%d healthy images blocked repair: %v", count, err)
		}
	}
}

func TestImageFileURISharedDefinitionExport(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	target := filepath.Join(filepath.Dir(file), "shared.png")
	if err := os.WriteFile(target, picture, 0600); err != nil {
		t.Fatal(err)
	}
	src := []byte("![first][img]\n\n[img]: " + testImageURI(target) + " \"title\"\n\n![second][img]\n")
	prepared, load, err := prepareExportMedia(s, s.session.Current(), src)
	if err != nil || bytes.Count(prepared, []byte("__markstack_media__")) != 2 {
		t.Fatal("invalid aliases", err)
	}
	checkAllMediaFormats(t, prepared, load, picture)
}

func TestImageAutoRepairCountsSharedContentOnce(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	p := filepath.Join(filepath.Dir(file), "shared.png")
	if err := os.WriteFile(p, picture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, 15<<20); err != nil {
		t.Fatal(err)
	}
	links := []assetledger.Change{{From: testImageURI(p)}, {From: strings.Replace(testImageURI(p), "file:///", "file://localhost/", 1)}}
	for i := 1; i <= 7; i++ {
		links = append(links, assetledger.Change{From: strings.Repeat("old/", i) + "shared.png"})
	}
	openDocumentAssets(s)
	access := s.media.manager.documentAssets.currentAccess(s)
	plan, err := assetledger.PlanRepairs(t.Context(), access, links, false)
	if err != nil || len(plan.Changes) != 9 {
		t.Fatal("nine aliases should fit", err)
	}
	checked, err := assetledger.PlanRepairs(t.Context(), access, plan.Changes, true)
	if err != nil || len(checked.Verified) != 1 || len(checked.Changes) != 9 {
		t.Fatal("duplicate content charged twice on confirmation", err)
	}
}

func TestImageFileURILocalhostAuditAndRelativeEscapes(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Dir(file)
	sub := filepath.Join(dir, "assets", "资料")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(sub, "图.png")
	if err := os.WriteFile(target, picture, 0600); err != nil {
		t.Fatal(err)
	}
	uri := strings.Replace(testImageURI(target), "file:///", "FILE://LOCALHOST/", 1)
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("![test]("+uri+")"), 0600); err != nil {
		t.Fatal(err)
	}
	audit, err := markdownmedia.Audit(t.Context(), dir)
	if err != nil || len(audit.Referenced) != 1 || len(audit.Orphans) != 0 {
		t.Fatal("localhost audit", err)
	}
	const relative = "assets/资料%2F图.png"
	data, _, err := readDocumentOrVaultAssetWithPath(s, s.session.Current(), relative)
	if err != nil || !bytes.Equal(data, picture) {
		t.Fatal("preview", err)
	}
	prepared, load, err := prepareExportMedia(s, s.session.Current(), []byte("![test]("+relative+")"))
	if err != nil {
		t.Fatal(err)
	}
	checkAllMediaFormats(t, prepared, load, picture)
}

func TestImageFileURINestedDestinationsKeepSourceOrder(t *testing.T) {
	s, d, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Dir(file)
	var uri []string
	for _, name := range []string{"outer.png", "inner.png"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
		uri = append(uri, testImageURI(p))
	}
	src := "![![b](" + uri[1] + ")](" + uri[0] + ")\n"
	doc := s.session.Current()
	doc.Replace(src)
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	s.mode = editMode
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	if len(a.refs) != 2 {
		t.Fatal("unexpected nested references", len(a.refs))
	}
	projected, load, err := prepareExportMedia(s, doc, []byte(src))
	if err != nil || bytes.Count(projected, []byte("__markstack_media__")) != 2 {
		t.Fatal("nested export", err)
	}
	checkAllMediaFormats(t, projected, load, picture)
	edits, err := assetledger.Patches(a.refs, len(a.source), map[string]string{uri[0]: "outer", uri[1]: "inner"})
	if err != nil || len(edits) != 2 || edits[0].End > edits[1].Start {
		t.Fatal("unordered nested patches", edits, err)
	}
	if err := a.startImageRepair(s, false); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	if len(a.changes) != 2 {
		t.Fatal(a.status)
	}
	if err := a.apply(s); err != nil {
		t.Fatal(err)
	}
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	if strings.Count(doc.Text(), "assets/") != 2 || !doc.Editor.Undo() || doc.Text() != src {
		t.Fatal("nested repair or undo failed", a.status)
	}
}

func TestImageAutoRepairCancellationAndRescan(t *testing.T) {
	s, d, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	for _, name := range []string{"a.png", "b.png"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), name), picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	doc := s.session.Current()
	src := "![one](old/a.png)\n![two](old/b.png)\n"
	doc.Replace(src)
	s.mode = editMode
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	for i := 0; i < 2; i++ {
		if err := a.startImageRepair(s, false); err != nil {
			t.Fatal(err)
		}
		pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
		if len(a.changes) != 2 || a.previewIndex != 0 || a.changes[1].Excluded {
			t.Fatal("stale review leaked into new scan")
		}
		clickID(t, d, assetControls.At(3))
		clickID(t, d, assetControls.At(14))
		clickID(t, d, assetControls.At(5))
		if len(a.changes) > 0 || a.previewIndex != 0 || a.repairScan.cancel != nil || doc.Text() != src {
			t.Fatal("review not canceled")
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), "assets")); !os.IsNotExist(err) {
		t.Fatal("cancel wrote image copies")
	}
}

func TestImageAutoRepairPrioritizesMissingBeforeURIBatchLimit(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	defer s.shutdownBackground()
	dir := filepath.Dir(file)
	var links []assetledger.Change
	for i := 0; i < 256; i++ {
		p := filepath.Join(dir, string(rune(0x4e00+i))+".png")
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
		links = append(links, assetledger.Change{From: testImageURI(p)})
	}
	if err := os.WriteFile(filepath.Join(dir, "missing.png"), picture, 0600); err != nil {
		t.Fatal(err)
	}
	links = append(links, assetledger.Change{From: "old/missing.png"})
	openDocumentAssets(s)
	access := s.media.manager.documentAssets.currentAccess(s)
	plan, err := assetledger.PlanRepairs(t.Context(), access, links, false)
	if err != nil || !plan.Limited || len(plan.Changes) != 256 || plan.Changes[0].From != "old/missing.png" {
		t.Fatal("file links crowded out missing images", err)
	}
	checked, err := assetledger.PlanRepairs(t.Context(), access, plan.Changes, true)
	if err != nil || len(checked.Changes) != 256 {
		t.Fatal(err)
	}
}
