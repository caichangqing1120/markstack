// Command markstack-lithe runs only as Lithe's stdio backend. MarkStack
// validates an in-memory edit. The host owns the live buffer and disk writes.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"

	_ "markstack/cmd/markstack/editoradapter"
	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func backend() *lithe.Backend {
	b := lithe.NewBackend("MarkStack").Version(protocol.Version)
	watches := documentWatches{host: b.Handle().Host(), active: make(map[watchKey]*lithe.Subscription)}
	b.OnContextsChanged(watches.contextsChanged)
	err := b.Function(protocol.Function, func(params json.RawMessage, call *lithe.Context) (any, error) {
		ctx := call.WorkspaceContext()
		if ctx == nil || call.Caller() != nil {
			return protocol.Reply{Code: "workspace"}, nil
		}
		var req protocol.Request
		dec := json.NewDecoder(bytes.NewReader(params))
		dec.DisallowUnknownFields()
		if !utf8.Valid(params) || dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.Page < 0 || req.Page > editorhost.MaxSnapshot/protocol.PageSize+1 {
			return protocol.Reply{Code: "invalid"}, nil
		}
		service := client{ctx: *ctx, host: call.Host(), watches: &watches}
		reply, err := service.handle(req)
		if err != nil {
			reply.Code = reason(err)
		}
		return reply, nil
	})
	if err != nil {
		panic(err)
	}
	return b
}

func main() { os.Exit(backend().Listen()) }

type summary struct {
	ID         string `json:"documentID"`
	Version    int    `json:"version"`
	Path       string `json:"path"`
	ReadOnly   bool   `json:"isReadOnly"`
	Dirty      bool   `json:"isDirty"`
	LineEnding string `json:"lineEnding"`
	Encoding   string `json:"encoding"`
}

func validDocument(d summary) bool {
	return d.ID != "" && d.Version >= 0 && fs.ValidPath(d.Path) && !strings.ContainsAny(d.Path, "\\:") &&
		strings.IndexFunc(d.Path, unicode.IsControl) < 0 && workspace.IsMarkdown(d.Path) &&
		(d.Encoding == "" || strings.EqualFold(d.Encoding, "utf-8"))
}

func caption(d summary) string { return protocol.Caption(d.Path) }

// Run the exact edit through MarkStack's native range contract first. This
// document has no backing file and is never used as an alternative save path.
func checkPatch(b editorhost.Buffer, e editorhost.Edit) error {
	d := session.New().Current()
	if b.Newline() == "\r\n" {
		d.InitializeEmptyNewline("\r\n")
	}
	d.ResetCleanContent("Markdown", b.Source)
	if err := d.EditRange(e.From, e.To, e.Text); err != nil {
		return err
	}
	if d.Text() != e.Next {
		return editorhost.ErrInvalidRange
	}
	return nil
}

type problem string

func (p problem) Error() string { return string(p) }

func reason(err error) string {
	var p problem
	var sdk *lithe.SdkError
	switch {
	case errors.As(err, &p):
		return string(p)
	case errors.Is(err, editorhost.ErrTooLarge):
		return "limit"
	case errors.As(err, &sdk):
		switch sdk.Code() {
		case "plugin.host.versionConflict":
			return "stale"
		case "plugin.host.diskChanged":
			return "disk"
		case "plugin.host.busy":
			return "busy"
		case "plugin.host.readOnly":
			return "readonly"
		case "plugin.host.limitExceeded":
			return "limit"
		case "plugin.host.notFound", "plugin.host.contextExpired":
			return "closed"
		case "plugin.host.authorityUnsupported":
			return "workspace"
		case "plugin.host.permissionDenied", "plugin.host.unavailable":
			return "unsupported"
		}
	}
	return "failed"
}
