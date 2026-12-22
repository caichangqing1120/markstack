package editorcore

import "testing"

func TestSlashQueryRejectsCodeAndURLs(t *testing.T) {
	if _, _, ok := SlashQuery("https://example.org/a"); ok {
		t.Fatal("URL became a slash command")
	}
	if _, _, ok := SlashQuery("/表格"); !ok {
		t.Fatal("CJK slash command missed")
	}
	if _, _, ok := SlashQuery("`/open"); ok {
		t.Fatal("slash command inside code")
	}
}
