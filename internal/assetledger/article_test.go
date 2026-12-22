package assetledger

import (
	"context"
	"errors"
	"testing"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

func TestAssetCollectionSkipsRemoteAndCanceledRequests(t *testing.T) {
	const src = "![a](https://example.invalid/a.png) ![b](b.png)"
	refs := markdownmedia.ImageReferences([]byte(src))
	if len(refs) != 2 {
		t.Fatal(refs)
	}
	a := Article{Refs: refs}
	c, err := a.Collect(map[string]string{refs[0].Destination: "unused"}, false)
	if err != nil || len(c) != 0 {
		t.Fatal(c, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Bundle(ctx, workspace.Snapshot{Text: src, Bytes: []byte(src)}, a.Access, refs); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := PlanRepairs(ctx, a.Access, []Change{{From: "missing.png"}}, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := PlanRepairs(t.Context(), a.Access, nil, true); !errors.Is(err, workspace.ErrConflict) {
		t.Fatal(err)
	}
}
