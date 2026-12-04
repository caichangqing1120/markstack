package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"
)

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeUIUnavailable  = -32001
	CodeUnreachable    = -32002
)

type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var errorMessages = map[int]string{
	CodeParseError: "Parse error", CodeInvalidRequest: "Invalid Request",
	CodeMethodNotFound: "Method not found", CodeInvalidParams: "Invalid params",
	CodeInternalError: "Internal error", CodeUIUnavailable: "UI unavailable",
	CodeUnreachable: "MarkStack MCP server unreachable",
}

func NewError(code int) *RPCError { return &RPCError{Code: code, Message: errorMessages[code]} }

type Handler interface {
	HandleMCP(context.Context, string, json.RawMessage) (any, *RPCError)
}

type Resource struct {
	URI      string `json:"uri"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
}

type ResourceContents struct {
	URI       string `json:"uri"`
	MimeType  string `json:"mimeType"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ToolResult struct {
	Content []TextContent `json:"content"`
	IsError bool          `json:"isError"`
}

func TextResult(text string, isError bool) ToolResult {
	return ToolResult{Content: []TextContent{{Type: "text", Text: text}}, IsError: isError}
}

func DecodeInt(raw json.RawMessage) (int, error) {
	value, err := strconv.Atoi(string(bytes.TrimSpace(raw)))
	if err != nil || !json.Valid(raw) {
		return 0, errors.New("expected a JSON integer")
	}
	return value, nil
}

func DecodeObject(raw json.RawMessage, dest any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return errors.New("expected a JSON object")
	}
	return json.Unmarshal(raw, dest)
}

func parseRequest(data []byte) (Request, *RPCError) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return Request{}, NewError(CodeParseError)
	}
	var request Request
	if DecodeObject(data, &request) != nil || request.JSONRPC != "2.0" || request.Method == "" || !validID(request.ID) {
		return Request{}, NewError(CodeInvalidRequest)
	}
	return request, nil
}

func validID(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	first := raw[0]
	return first == '"' || first == '-' || first >= '0' && first <= '9' || string(raw) == "null"
}

func Handle(ctx context.Context, data []byte, handler Handler) (Response, bool) {
	request, rpcErr := parseRequest(data)
	if rpcErr != nil {
		return Response{JSONRPC: "2.0", Error: rpcErr}, false
	}
	return handleRequest(ctx, request, handler)
}

func handleRequest(ctx context.Context, request Request, handler Handler) (Response, bool) {
	if len(request.ID) == 0 {
		return Response{}, true
	}
	response := Response{JSONRPC: "2.0", ID: request.ID}
	switch request.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if DecodeObject(request.Params, &params) != nil || (params.ProtocolVersion != "2024-11-05" && params.ProtocolVersion != "2025-03-26" && params.ProtocolVersion != "2025-06-18") {
			response.Error = NewError(CodeInvalidParams)
		} else {
			response.Result = map[string]any{
				"protocolVersion": params.ProtocolVersion,
				"capabilities":    map[string]struct{}{"tools": {}, "resources": {}},
				"serverInfo":      map[string]string{"name": "MarkStack", "version": "1.0"},
			}
		}
	case "ping":
		response.Result = struct{}{}
	case "tools/list", "tools/call", "resources/list", "resources/read":
		if handler == nil {
			response.Error = NewError(CodeInternalError)
		} else {
			response.Result, response.Error = handler.HandleMCP(ctx, request.Method, request.Params)
			if response.Error != nil {
				response.Result = nil
			}
		}
	default:
		response.Error = NewError(CodeMethodNotFound)
	}
	return response, false
}
