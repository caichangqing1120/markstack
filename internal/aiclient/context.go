package aiclient

import (
	"errors"
	"strings"
	"unicode/utf8"
)

type ContextItem struct {
	ID, Title, Text string
	Truncated       bool
	// OverheadBytes reserves the serialized title, delimiters, and other
	// metadata sent around Text, within both byte budgets.
	OverheadBytes int
}

const contextOmission = "\n[... omitted ...]\n"

// AssembleContext allocates a separate result and budgets reference text in
// bytes, in the visible attachment order. An exhausted budget leaves an empty,
// marked item so the caller can show that an attachment will not be sent.
func AssembleContext(items []ContextItem, totalBytes, perItemBytes int) ([]ContextItem, error) {
	if totalBytes <= 0 || perItemBytes <= 0 {
		return nil, errors.New("context byte budgets must be positive")
	}
	remaining := totalBytes
	for _, item := range items {
		if item.OverheadBytes < 0 || item.OverheadBytes > perItemBytes || item.OverheadBytes > remaining {
			return nil, errors.New("context metadata exceeds byte budget")
		}
		remaining -= item.OverheadBytes
	}
	result := make([]ContextItem, len(items))
	for index, item := range items {
		if !utf8.ValidString(item.Text) {
			return nil, errors.New("context text must be valid UTF-8")
		}
		limit := min(remaining, perItemBytes-item.OverheadBytes)
		result[index] = item
		if len(item.Text) > limit {
			result[index].Text = truncateContext(item.Text, limit)
			result[index].Truncated = true
		}
		remaining -= len(result[index].Text)
	}
	return result, nil
}

func truncateContext(value string, limit int) string {
	head := limit
	if limit > len(contextOmission)+8 {
		content := limit - len(contextOmission)
		head = content * 2 / 3
		tail := len(value) - (content - head)
		for head > 0 && !utf8.RuneStart(value[head]) {
			head--
		}
		for tail < len(value) && !utf8.RuneStart(value[tail]) {
			tail++
		}
		return value[:head] + contextOmission + value[tail:]
	}
	for head > 0 && !utf8.RuneStart(value[head]) {
		head--
	}
	return strings.Clone(value[:head])
}
