// Package protocol is private to MarkStack's native view and its stdio backend.
// No filesystem path or arbitrary source range is accepted from the view.
package protocol

const (
	ID       = "io.github.caichangqing1120.markstack"
	ViewID   = ID + ".editor"
	Function = "markstack.document"
	Version  = "0.2.1"
	// Keep ordinary documents on one continuous native scroll surface. This
	// only widens the projection window. The host snapshot remains bounded.
	PageSize = 64
)

type Target struct {
	ID      string `json:"id,omitempty"`
	Version int    `json:"version,omitempty"`
	Token   string `json:"token,omitempty"`
}

// Focus is a backend-computed destination in the acknowledged revision.
// Trailing counts newly typed line breaks omitted by the Markdown parser.
type Focus struct {
	Index    int `json:"index"`
	Caret    int `json:"caret"`
	Trailing int `json:"trailing,omitempty"`
}

type Change struct {
	Trailing int    `json:"trailing,omitempty"`
	Index    int    `json:"index"`
	Text     string `json:"text,omitempty"`
	Action   string `json:"action,omitempty"`
	Start    int    `json:"start,omitempty"`
	End      int    `json:"end,omitempty"`
}

type Request struct {
	Target
	Op     string  `json:"op"`
	Title  string  `json:"title,omitempty"`
	Page   int     `json:"page,omitempty"`
	Change *Change `json:"change,omitempty"`
}

type Block struct {
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Preview  string `json:"preview,omitempty"`
	Editable bool   `json:"editable,omitempty"`
	Task     bool   `json:"task,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
}

type Reply struct {
	Focus *Focus `json:"focus,omitempty"`
	Target
	Scope    string  `json:"scope,omitempty"`
	Code     string  `json:"code,omitempty"`
	Title    string  `json:"title,omitempty"`
	Path     string  `json:"path,omitempty"`
	ReadOnly bool    `json:"readOnly,omitempty"`
	Dirty    bool    `json:"dirty,omitempty"`
	Applied  bool    `json:"applied,omitempty"`
	Saved    bool    `json:"saved,omitempty"`
	Total    int     `json:"total,omitempty"`
	Page     int     `json:"page,omitempty"`
	Blocks   []Block `json:"blocks,omitempty"`
	Source   string  `json:"source,omitempty"`
}
