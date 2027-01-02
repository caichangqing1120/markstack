// Package protocol is private to MarkStack's native view and its stdio backend.
// No filesystem path or arbitrary source range is accepted from the view.
package protocol

const (
	ID            = "io.github.caichangqing1120.markstack"
	ViewID        = ID + ".editor"
	Function      = "markstack.document"
	Version       = "0.4.1"
	EditorID      = ID + ".markdown"
	DocumentTopic = "markstack.document.changed"
	// Compatibility window for older callers that do not request Canvas.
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
	Last     int    `json:"last,omitempty"`
	Trailing int    `json:"trailing,omitempty"`
	Row      int    `json:"row,omitempty"`
	Column   int    `json:"column,omitempty"`
	Index    int    `json:"index"`
	Text     string `json:"text,omitempty"`
	Action   string `json:"action,omitempty"`
	Start    int    `json:"start,omitempty"`
	End      int    `json:"end,omitempty"`
}

type DocumentEvent struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Dirty    bool   `json:"dirty"`
	ReadOnly bool   `json:"readOnly"`
	Closed   bool   `json:"closed"`
}

type Request struct {
	Bound  bool   `json:"bound,omitempty"`
	Canvas bool   `json:"canvas,omitempty"`
	URL    string `json:"url,omitempty"`
	Target
	Op     string  `json:"op"`
	Title  string  `json:"title,omitempty"`
	Page   int     `json:"page,omitempty"`
	Change *Change `json:"change,omitempty"`
}

type Cell struct {
	Row, Column int
	Text        string
}
type Style struct {
	Start, End int
	Kind       string
}
type Block struct {
	TableSlots   int      `json:"-"`
	ImageTargets []string `json:"-"`
	Cells        []Cell   `json:"-"`
	Styles       []Style  `json:"-"`
	Image        bool     `json:"-"`

	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Preview  string `json:"preview,omitempty"`
	Editable bool   `json:"editable,omitempty"`
	Task     bool   `json:"task,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
}

type Picture struct {
	TargetOffset  int `json:"TargetOffset,omitempty"`
	Markup        string
	Data          []byte
	Width, Height int
}
type Reply struct {
	Focus    *Focus    `json:"focus,omitempty"`
	Pictures []Picture `json:"pictures,omitempty"`

	Markdown []byte `json:"markdown,omitempty"`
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
