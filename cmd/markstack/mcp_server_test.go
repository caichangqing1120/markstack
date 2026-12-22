package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/exportpdf"
	"markstack/internal/mcpserver"
)

func mcpFixture(t *testing.T) (*model, *app.Driver, string) {
	t.Helper()
	state, driver := testDriver(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"note.md":           "# 甲🙂\r\n\r\n正文 [literal].\r\n",
		"link.md":           "[See note](note.md)\n",
		"assets/orphan.png": "unreferenced",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("workspace not opened: %v", err)
	}
	if !state.openFile(filepath.Join(root, "note.md")) {
		t.Fatal(state.message)
	}
	state.ai.config = aiclient.DefaultConfig()
	pumpProposal(t, driver)
	return state, driver, root
}

func mcpCall(t *testing.T, state *model, method string, params any) mcpserver.Response {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan mcpserver.Response, 1)
	go func() {
		response, _ := mcpserver.Handle(ctx, body, mcpHandler{state: state})
		result <- response
	}()
	for {
		state.drainAsync()
		select {
		case response := <-result:
			return response
		case <-ctx.Done():
			t.Fatal("MCP call did not finish while UI was pumped")
		case <-time.After(time.Millisecond):
		}
	}
}

func mcpToolCall(t *testing.T, state *model, name string, args map[string]any, wantError bool) string {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	response := mcpCall(t, state, "tools/call", map[string]any{"name": name, "arguments": args})
	result, ok := response.Result.(mcpserver.ToolResult)
	if response.Error != nil || !ok || result.IsError != wantError || len(result.Content) != 1 || result.Content[0].Type != "text" {
		t.Fatalf("%s returned %+v, RPC error %+v", name, response.Result, response.Error)
	}
	return result.Content[0].Text
}

func TestMCPReadToolsResourcesAndComposition(t *testing.T) {
	state, driver, root := mcpFixture(t)
	document := state.session.Current()
	document.Editor.SetSelection(text.Range{Start: 2, End: 4})
	var active struct {
		Text           string `json:"text"`
		BaseHash       string `json:"baseHash"`
		SelectionStart int    `json:"selectionStart"`
		SelectionEnd   int    `json:"selectionEnd"`
	}
	if err := json.Unmarshal([]byte(mcpToolCall(t, state, "get_active_document", nil, false)), &active); err != nil || active.SelectionStart != 2 || active.SelectionEnd != 9 || active.Text != document.Text() || active.BaseHash != editproposal.ComputeHash(document.Text()) {
		t.Fatalf("active snapshot %+v (%v)", active, err)
	}
	for _, test := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_outline", nil, "甲🙂"},
		{"list_workspace_files", nil, "link.md"},
		{"search_workspace", map[string]any{"query": "[literal]", "maxResults": 1000}, "[literal]"},
		{"get_backlinks", map[string]any{"target": "note.md"}, "link.md"},
		{"scan_orphan_images", nil, "assets/orphan.png"},
		{"get_proposal_status", map[string]any{"proposalId": "missing"}, "not_found"},
	} {
		if got := mcpToolCall(t, state, test.tool, test.args, test.want == "not_found"); !strings.Contains(got, test.want) {
			t.Errorf("%s returned %s, want %s", test.tool, got, test.want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "assets", "orphan.png")); err != nil {
		t.Fatal(err)
	}
	for uri, want := range map[string]string{
		"markstack://document/active":  document.Text(),
		"markstack://document/outline": "甲🙂",
		"markstack://workspace/tree":   "note.md",
	} {
		response := mcpCall(t, state, "resources/read", map[string]string{"uri": uri})
		data, _ := json.Marshal(response.Result)
		var result struct {
			Contents []mcpserver.ResourceContents `json:"contents"`
		}
		if err := json.Unmarshal(data, &result); err != nil || response.Error != nil || len(result.Contents) != 1 || result.Contents[0].URI != uri || !strings.Contains(result.Contents[0].Text, want) {
			t.Errorf("resource %s returned %s (%+v)", uri, data, response.Error)
		}
	}
	if err := driver.Compose("拼"); err != nil {
		t.Fatal(err)
	}
	if got := mcpToolCall(t, state, "get_active_document", nil, true); got != "document_composing" {
		t.Fatalf("composing active document returned %s", got)
	}
	response := mcpCall(t, state, "resources/read", map[string]string{"uri": "markstack://document/active"})
	if response.Error == nil || response.Error.Message != "document_composing" {
		t.Fatalf("composing resource returned %+v", response)
	}
}

func TestMCPWriteGateProposalAndExportConfirmation(t *testing.T) {
	state, driver, root := mcpFixture(t)
	for _, tool := range []string{"propose_edit", "export_document"} {
		if got := mcpToolCall(t, state, tool, nil, true); got != "write_disabled" {
			t.Fatalf("%s returned %s", tool, got)
		}
	}
	state.ai.config.ServerAllowWrite = true
	state.preferences.HidePDFTOC = true
	state.preferences.PDFHeader = true
	state.preferences.PDFFooter = true
	state.preferences.PDFPreset = "compact"
	document := state.session.Current()
	const original = "甲🙂"
	args := map[string]any{"start": 2, "end": 2 + len(original), "baseHash": editproposal.ComputeHash(document.Text()), "originalText": original, "proposedText": "New heading"}
	args["start"] = 2.5
	mcpToolCall(t, state, "propose_edit", args, true)
	args["start"] = 2
	var queued struct {
		ProposalID string `json:"proposalId"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal([]byte(mcpToolCall(t, state, "propose_edit", args, false)), &queued); err != nil || queued.ProposalID == "" || queued.Status != "pending" {
		t.Fatalf("proposal returned %+v (%v)", queued, err)
	}
	pumpProposal(t, driver)
	clickID(t, driver, state.proposals.reviews[queued.ProposalID].buttonID(proposalReplace))
	status := mcpToolCall(t, state, "get_proposal_status", map[string]any{"proposalId": queued.ProposalID}, false)
	if !strings.Contains(status, `"status":"accepted"`) || !strings.Contains(document.Text(), "New heading") {
		t.Fatalf("proposal was not accepted: %q, %s", document.Text(), status)
	}
	if err := os.WriteFile(filepath.Join(root, "taken.html"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	symlinkCreated := os.Symlink(outside, filepath.Join(root, "linked")) == nil
	for _, invalid := range []string{"../escape.html", "nested/../escape.html", "spaced /file.html", "ads:stream.html", "taken.html", "wrong.pdf", "nested./file.html"} {
		mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": invalid}, true)
	}
	if symlinkCreated {
		mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": "linked/escape.html"}, true)
	}
	for name, value := range map[string]any{"includeTOC": false, "showHeader": false, "footerPageNumbers": false, "preset": ""} {
		mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": "never.html", name: value}, true)
	}
	for name, value := range map[string]any{"includeTOC": nil, "showHeader": "true", "footerPageNumbers": 1, "preset": "other"} {
		mcpToolCall(t, state, "export_document", map[string]any{"format": "pdf", "relativePath": "never.pdf", name: value}, true)
	}
	mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": "raced.html"}, false)
	if options := state.aiCtrl().currentExportReview().request; options.IncludeTOC || options.ShowHeader || options.FooterPageNumbers || options.Preset != "" {
		t.Fatalf("HTML review contains PDF-only options: %+v", options)
	}
	if err := os.WriteFile(filepath.Join(root, "raced.html"), []byte("other writer"), 0600); err != nil {
		t.Fatal(err)
	}
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	if data, err := os.ReadFile(filepath.Join(root, "raced.html")); err != nil || string(data) != "other writer" {
		t.Fatalf("target created after queuing changed: %q (%v)", data, err)
	}
	if symlinkCreated {
		mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": "new-link/escape.html"}, false)
		if err := os.Symlink(outside, filepath.Join(root, "new-link")); err != nil {
			t.Fatal(err)
		}
		pumpProposal(t, driver)
		clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
		if _, err := os.Stat(filepath.Join(outside, "escape.html")); !os.IsNotExist(err) {
			t.Fatalf("symlink created after queuing was followed: %v", err)
		}
	}
	longPath := strings.Repeat("long-directory/", 10) + "final-name.html"
	mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": longPath}, false)
	pumpProposal(t, driver)
	fullPathHint := false
	for _, hit := range driver.Snapshot().Hits {
		fullPathHint = fullPathHint || hit.Hint == longPath
	}
	if !fullPathHint || !hasText(driver, "final-name.html") {
		t.Fatal("long export destination does not show the filename and full-path hint")
	}
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalCancelExport))
	for _, format := range []string{"pdf", "html", "docx"} {
		path := "exports/new/note." + format
		request := mcpToolCall(t, state, "export_document", map[string]any{"format": format, "relativePath": path}, false)
		if !strings.Contains(request, `"status":"pending"`) || !strings.Contains(request, `"requestId":`) {
			t.Fatal(request)
		}
		fullPath := filepath.Join(root, filepath.FromSlash(path))
		if _, err := os.Stat(fullPath); !os.IsNotExist(err) {
			t.Fatalf("export exists before user confirmation: %v", err)
		}
		if format == "pdf" {
			options := state.aiCtrl().currentExportReview().request
			if options.IncludeTOC || !options.ShowHeader || !options.FooterPageNumbers || options.Preset != "compact" {
				t.Fatalf("PDF defaults were not inherited: %+v", options)
			}
			if _, err := os.Stat(filepath.Join(root, "exports")); !os.IsNotExist(err) {
				t.Fatalf("export created directories before user confirmation: %v", err)
			}
		}
		pumpProposal(t, driver)
		clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
		data, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatal(err)
		}
		switch format {
		case "pdf":
			if !bytes.HasPrefix(data, []byte("%PDF-")) {
				t.Fatal("invalid PDF")
			}
		case "html":
			if !bytes.Contains(data, []byte("New heading")) {
				t.Fatal("invalid HTML")
			}
		case "docx":
			archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			if file, err := archive.Open("word/document.xml"); err != nil {
				t.Fatal(err)
			} else {
				file.Close()
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "taken.html")); err != nil || string(data) != "existing" {
		t.Fatalf("existing destination changed: %q (%v)", data, err)
	}
}

func TestMCPHeadlessLifecycleAndUIUnavailable(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", "")
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	state := newModel()
	state.mcpCoord().loadAIConfig()
	state.ai.config.ServerEnabled = true
	state.mcpCoord().startConfiguredServer()
	if state.ai.store != nil || state.mcp.runtime.Server != nil || state.mcp.runtime.RuntimePath != "" {
		t.Fatal("headless startup used implicit config or TCP")
	}
	path := filepath.Join(t.TempDir(), "private", "runtime.json")
	if err := state.mcpCoord().startServerForTest(0, path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(state.shutdownBackground)
	var output bytes.Buffer
	if err := mcpserver.RunStdioBridge(context.Background(), strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":\"live\",\"method\":\"ping\"}\n"), &output, &output, path); err != nil || !strings.Contains(output.String(), `"id":"live"`) {
		t.Fatalf("test listener bridge: %s (%v)", &output, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	data := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q}}`, "get_active_document"))
	response, _ := mcpserver.Handle(ctx, data, mcpHandler{state: state})
	if response.Error == nil || response.Error.Code != mcpserver.CodeUIUnavailable {
		t.Fatalf("unavailable UI returned %+v", response)
	}
	state.shutdownBackground()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("shutdown left runtime file: %v", err)
	}
}

func TestMCPSettingsSectionScrollMaskAndSave(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "private", "ai.json")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", path)
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	state.preferences.Labs.MCPServer = true
	state.mcpCoord().loadAIConfig()
	state.openSettingsSection(settingsGeneral)
	pumpProposal(t, driver)
	if settingsAbout != 4 || settingsAI != 5 || settingsMCP != 6 {
		t.Fatalf("settings sections changed: about=%v AI=%v MCP=%v", settingsAbout, settingsAI, settingsMCP)
	}
	clickID(t, driver, settingsAboutID)
	clickID(t, driver, settingsMCPID)
	if state.settings.section != settingsMCP || !hasText(driver, "MCP") {
		t.Fatal("MCP settings are not visible")
	}
	clickID(t, driver, mcpAllowWriteID)
	if config, err := state.ai.store.Load(); err != nil || !config.ServerAllowWrite || config.ServerEnabled {
		t.Fatalf("local MCP settings were not persisted: %v", err)
	}
	scrollToAIMCPControl(t, driver, mcpExternalOpenAddID, 72)
	clickID(t, driver, mcpExternalOpenAddID)
	clickID(t, driver, mcpExternalNameID)
	if err := driver.Type("Local resources"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, mcpExternalTargetID)
	if err := driver.Type("/path/to/mcp"); err != nil {
		t.Fatal(err)
	}
	scrollToAIMCPControl(t, driver, mcpExternalAddID, 72)
	clickID(t, driver, mcpExternalAddID)
	if config, err := state.ai.store.Load(); err != nil || len(config.MCPServers) != 1 || !config.MCPServers[0].Enabled || config.MCPServers[0].Command != "/path/to/mcp" {
		t.Fatalf("external MCP source was not persisted: %v", err)
	}
	scrollToAIMCPControl(t, driver, mcpExternalSwitch.At(0), 72)
	clickID(t, driver, mcpExternalSwitch.At(0))
	if config, err := state.ai.store.Load(); err != nil || len(config.MCPServers) != 1 || config.MCPServers[0].Enabled {
		t.Fatalf("external MCP source was not disabled: %v", err)
	}
	clickID(t, driver, mcpExternalDelete.At(0))
	if config, err := state.ai.store.Load(); err != nil || len(config.MCPServers) != 0 {
		t.Fatalf("external MCP source was not deleted: %v", err)
	}
	clickID(t, driver, settingsAIID)
	if state.settings.section != settingsAI || !hasText(driver, "AI Assistant") {
		t.Fatal("AI Assistant settings are not visible")
	}
	clickID(t, driver, aiProfileAddID)
	clickID(t, driver, aiAPIKeyID)
	if err := driver.Type("secret-test-key"); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == aiAPIKeyID && (!hit.Secure || hit.Value != "") {
			t.Fatal("AI key exposed to accessibility")
		}
	}
	if hasText(driver, "secret-test-key") || driver.Snapshot().Editor == nil || !driver.Snapshot().Editor.Secure {
		t.Fatal("AI key input is not masked")
	}
	scrollToAIMCPControl(t, driver, aiSaveID, 72)
	clickID(t, driver, aiSaveID)
	if config, err := state.ai.store.Load(); err != nil || config.Provider != "openai" || config.APIKey != "secret-test-key" || !config.ServerAllowWrite {
		t.Fatalf("AI settings were not persisted: %v", err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.ai.form != nil {
		t.Fatalf("dismiss settings: %v", err)
	}
}

func scrollToAIMCPControl(t *testing.T, driver *app.Driver, id gfx.ID, delta float32) {
	t.Helper()
	for range 50 {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id && hit.Bounds.Height > 12 {
				return
			}
		}
		scrollSettings(t, driver, delta)
	}
	t.Fatalf("control %v did not appear while scrolling", id)
}

func TestMCPToolsListRespectsWriteGateAndSearchValidation(t *testing.T) {
	state, _, _ := mcpFixture(t)
	listNames := func() []string {
		response := mcpCall(t, state, "tools/list", map[string]any{})
		if response.Error != nil {
			t.Fatalf("tools/list error: %+v", response.Error)
		}
		raw, err := json.Marshal(response.Result)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(body.Tools))
		for _, tool := range body.Tools {
			names = append(names, tool.Name)
		}
		return names
	}
	state.ai.config.ServerAllowWrite = false
	readOnly := listNames()
	if len(readOnly) != 9 {
		t.Fatalf("expected 9 read-only tools when write disabled, got %v", readOnly)
	}
	for _, name := range readOnly {
		if name == "propose_edit" || name == "propose_workspace_edit" || name == "propose_workspace_changeset" || name == "export_document" {
			t.Fatalf("write tool %s advertised while ServerAllowWrite=false", name)
		}
	}
	state.ai.config.ServerAllowWrite = true
	if all := listNames(); len(all) != 13 {
		t.Fatalf("expected 13 tools when write enabled, got %v", all)
	}
	badSearch := mcpCall(t, state, "tools/call", map[string]any{
		"name":      "search_workspace",
		"arguments": map[string]any{"query": "正文", "maxResults": 0},
	})
	result, ok := badSearch.Result.(mcpserver.ToolResult)
	if !ok || !result.IsError || result.Content[0].Text != "invalid_arguments" {
		t.Fatalf("expected invalid_arguments for maxResults=0, got %+v", badSearch)
	}
}

func TestMCPExportAlignsWithUIExpansionAndSerifToggle(t *testing.T) {
	t.Setenv("MARKSTACK_PDF_FONT", "")
	state, driver, root := mcpFixture(t)
	state.ai.config.ServerAllowWrite = true
	state.preferences.BodyFont = "serif"
	if err := os.WriteFile(filepath.Join(root, "snippet.md"), []byte("TRANSCLUDED_PARITY_TOKEN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bib := "@article{smith2024,\n  author = {Smith, Jane},\n  title = {Parity Reference Title},\n  year = {2024}\n}\n"
	if err := os.WriteFile(filepath.Join(root, "refs.bib"), []byte(bib), 0o600); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(root, "parity.md")
	note := "# Parity Note\n\n![[snippet]]\n\nSee citation [@smith2024].\n"
	if err := os.WriteFile(notePath, []byte(note), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(notePath) {
		t.Fatalf("openFile failed: %s", state.message)
	}

	// HTML export expands transclusions + BibTeX and honors BodyFont.
	mcpToolCall(t, state, "export_document", map[string]any{"format": "html", "relativePath": "out/parity.html"}, false)
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	htmlBytes, err := os.ReadFile(filepath.Join(root, "out", "parity.html"))
	if err != nil {
		t.Fatal(err)
	}
	htmlText := string(htmlBytes)
	if !strings.Contains(htmlText, "TRANSCLUDED_PARITY_TOKEN") || !strings.Contains(htmlText, "Parity Reference Title") {
		t.Fatalf("MCP HTML export missed transclusion or BibTeX expansion")
	}
	if !strings.Contains(htmlText, "Songti SC") {
		t.Fatalf("MCP HTML export did not honor BodyFont=serif")
	}

	// PDF academic export honors system serif toggle when an embeddable OS serif font is available.
	_, _, hasSerif := exportpdf.SystemSerifFontInfo()
	state.preferences.PDFDisableSystemSerif = false
	mcpToolCall(t, state, "export_document", map[string]any{"format": "pdf", "relativePath": "out/academic-serif.pdf", "preset": "academic"}, false)
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	pdfSerif, err := os.ReadFile(filepath.Join(root, "out", "academic-serif.pdf"))
	if err != nil || !bytes.HasPrefix(pdfSerif, []byte("%PDF-")) {
		t.Fatalf("MCP academic PDF export failed: %v", err)
	}
	state.preferences.PDFDisableSystemSerif = true
	mcpToolCall(t, state, "export_document", map[string]any{"format": "pdf", "relativePath": "out/academic-sans.pdf", "preset": "academic"}, false)
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	pdfSans, err := os.ReadFile(filepath.Join(root, "out", "academic-sans.pdf"))
	if err != nil || !bytes.HasPrefix(pdfSans, []byte("%PDF-")) {
		t.Fatalf("MCP academic sans PDF export failed: %v", err)
	}
	serifFonts := bytes.Count(pdfSerif, []byte("/Subtype /Type0"))
	sansFonts := bytes.Count(pdfSans, []byte("/Subtype /Type0"))
	if sansFonts < 1 {
		t.Fatalf("expected at least one Type0 font when PDFDisableSystemSerif=true, got %d", sansFonts)
	}
	if hasSerif && serifFonts <= sansFonts {
		t.Fatalf("expected serif PDF to embed more Type0 fonts than sans PDF, got serif=%d sans=%d", serifFonts, sansFonts)
	}

	// Restricted fsType primary font fails closed in MCP PDF export.
	restrictedPath := writeRestrictedFSTypeTTF(t, t.TempDir(), 0x0002)
	t.Setenv("MARKSTACK_PDF_FONT", restrictedPath)
	mcpToolCall(t, state, "export_document", map[string]any{"format": "pdf", "relativePath": "out/blocked.pdf"}, false)
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	if _, statErr := os.Stat(filepath.Join(root, "out", "blocked.pdf")); !os.IsNotExist(statErr) {
		t.Fatalf("MCP PDF export wrote file despite restricted fsType font: %v", statErr)
	}
}
