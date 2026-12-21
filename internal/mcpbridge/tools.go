package mcpbridge

import "markstack/internal/mcpserver"

const (
	ActiveURI  = "markstack://document/active"
	OutlineURI = "markstack://document/outline"
	TreeURI    = "markstack://workspace/tree"

	// ReadOnlyToolCount is the number of read-only tools exposed when writes
	// are disabled.
	ReadOnlyToolCount = 9
)

// Object is a JSON object schema fragment.
type Object = map[string]any

// ToolDefinition is one MCP tool descriptor.
type ToolDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema Object `json:"inputSchema"`
}

// Resources lists the MCP resources exposed by MarkStack.
var Resources = []mcpserver.Resource{
	{URI: ActiveURI, Name: "Active document", MimeType: "text/plain"},
	{URI: OutlineURI, Name: "Document outline", MimeType: "application/json"},
	{URI: TreeURI, Name: "Workspace file tree", MimeType: "application/json"},
}

// Type returns a JSON schema type object.
func Type(kind string) Object { return Object{"type": kind} }

// Schema builds an object schema with optional required properties.
func Schema(properties Object, required ...string) Object {
	if properties == nil {
		properties = Object{}
	}
	schema := Object{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func changesetSchema() Object {
	itemSchema := Object{
		"type": "object",
		"properties": Object{
			"path":            Type("string"),
			"originalText":    Type("string"),
			"proposedText":    Type("string"),
			"createIfMissing": Type("boolean"),
		},
		"required":             []string{"path", "originalText", "proposedText"},
		"additionalProperties": false,
	}
	return Schema(Object{
		"title":   Type("string"),
		"changes": Object{"type": "array", "items": itemSchema},
	}, "changes")
}

func exportSchema() Object {
	properties := Object{
		"format":       Object{"type": "string", "enum": []string{"pdf", "html", "docx"}},
		"relativePath": Object{"type": "string", "minLength": 1},
		"includeTOC":   Type("boolean"), "showHeader": Type("boolean"), "footerPageNumbers": Type("boolean"),
		"preset": Object{"type": "string", "enum": []string{"", "standard", "compact", "academic"}},
	}
	schema := Schema(properties, "format", "relativePath")
	var choices []Object
	for _, format := range []string{"pdf", "html", "docx"} {
		entry := Object{"properties": Object{
			"format": Object{"const": format}, "relativePath": Object{"pattern": `\.` + format + `$`},
		}}
		if format != "pdf" {
			var forbidden []Object
			for _, name := range []string{"includeTOC", "showHeader", "footerPageNumbers", "preset"} {
				forbidden = append(forbidden, Object{"required": []string{name}})
			}
			entry["not"] = Object{"anyOf": forbidden}
		}
		choices = append(choices, entry)
	}
	schema["oneOf"] = choices
	return schema
}

// Tools returns all 13 MCP tool definitions.
func Tools() []ToolDefinition {
	return []ToolDefinition{
		{"get_active_document", "Read the committed document, SHA-256 base hash and UTF-8 byte selection", Schema(nil)},
		{"get_outline", "Read the active document's headings", Schema(nil)},
		{"list_workspace_files", "List up to 1000 entries in the open workspace", Schema(nil)},
		{"read_workspace_file", "Read any UTF-8 Markdown, rich text, or code file in the open workspace by relative path along with its SHA-256 baseHash", Schema(Object{"path": Type("string")}, "path")},
		{"search_workspace", "Search the open workspace for literal text or tag:/path:/title: operators (up to 100 hits)", Schema(Object{"query": Type("string"), "maxResults": Type("integer")}, "query")},
		{"get_backlinks", "Find links to a workspace Markdown file, or to the active file if target is omitted", Schema(Object{"target": Type("string")})},
		{"scan_orphan_images", "Find unused workspace images without deleting anything", Schema(nil)},
		{"audit_workspace_health", "Audit workspace for broken standard/wiki links, orphan media assets, frontmatter anomalies, rich HTML (.mh) files, and index cache status", Schema(nil)},
		{"get_proposal_status", "Look up a pending or recently finished edit proposal or workspace changeset", Schema(Object{"proposalId": Type("string")}, "proposalId")},
		{"propose_edit", "Queue a replacement of a UTF-8 byte range on the active document for manual review", Schema(Object{
			"start": Type("integer"), "end": Type("integer"), "baseHash": Type("string"),
			"originalText": Type("string"), "proposedText": Type("string"),
		}, "start", "end", "baseHash", "originalText", "proposedText")},
		{"propose_workspace_edit", "Open or create a workspace Markdown file by relative path and queue a UTF-8 byte-range replacement proposal for manual diff review", Schema(Object{
			"path": Type("string"), "start": Type("integer"), "end": Type("integer"), "baseHash": Type("string"),
			"originalText": Type("string"), "proposedText": Type("string"), "createIfMissing": Type("boolean"),
		}, "path", "start", "end", "baseHash", "originalText", "proposedText")},
		{"propose_workspace_changeset", "Queue a multi-file Markdown changeset (up to 20 files) for unified visual diff review with automatic local history backup", changesetSchema()},
		{"export_document", "Request approval to export the active Markdown document to a new workspace file", exportSchema()},
	}
}

// ToolsFor returns the tool list allowed by the write gate: read-only tools
// when allowWrite is false, all tools otherwise.
func ToolsFor(allowWrite bool) []ToolDefinition {
	tools := Tools()
	if allowWrite {
		return tools
	}
	return tools[:ReadOnlyToolCount]
}

// IsWriteTool reports whether name is one of the four write tools.
func IsWriteTool(name string) bool {
	switch name {
	case "propose_edit", "propose_workspace_edit", "propose_workspace_changeset", "export_document":
		return true
	default:
		return false
	}
}
