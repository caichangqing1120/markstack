package updatecoord

import (
	"testing"

	"github.com/vivaui/viva/update"

	"markstack/internal/i18n"
	"markstack/internal/updater"
)

func TestUpdateSnapshotMessagesAndStaleOffer(t *testing.T) {
	en := i18n.Locale("en")
	s := State{Phase: Available, Offer: &updater.Offer{Version: "0.2.0"}}
	if v := s.StatusText(en, "stable", "github", true, false); v == "" {
		t.Fatal(v)
	}
	s.Offer = nil
	if v := s.StatusText(en, "stable", "github", true, false); v == "" {
		t.Fatal("missing status")
	}
	if len(s.Highlights(en, 2)) > 0 {
		t.Fatal("invented release notes")
	}
	s.Err = update.ErrSignature
	if v, _ := s.ErrorSummary(en); v != "Update signature verification failed" {
		t.Fatal(v)
	}
	if zh, _ := s.ErrorSummary(i18n.Locale("zh-CN")); zh != "更新签名校验未通过，已拒绝安装" {
		t.Fatal(zh)
	}
}
