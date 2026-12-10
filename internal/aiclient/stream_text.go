package aiclient

import (
	"errors"
	"strings"
)

type streamText struct {
	onDelta    func(string)
	onProgress func(StreamProgress)
	total      int
	generating bool
	tags       thinkTagSplitter
}

func (stream *streamText) write(delta string, progress StreamProgress) error {
	if len(delta)+len(progress.Reasoning) > maxResponseBytes-stream.total {
		return ErrResponseTooLarge
	}
	if strings.ContainsRune(delta, 0) || strings.ContainsRune(progress.Reasoning, 0) {
		return errors.New("AI stream contains invalid text")
	}
	stream.total += len(delta) + len(progress.Reasoning)
	if progress.Stage != "" {
		reportProgress(stream.onProgress, progress)
	}
	text, reasoning := stream.tags.push(delta)
	if reasoning != "" {
		reportProgress(stream.onProgress, StreamProgress{Stage: StageThinking, Reasoning: reasoning})
	}
	stream.emit(text)
	return nil
}

func (stream *streamText) emit(text string) {
	if text == "" {
		return
	}
	if !stream.generating {
		stream.generating = true
		reportProgress(stream.onProgress, StreamProgress{Stage: StageGenerating})
	}
	if stream.onDelta != nil {
		stream.onDelta(text)
	}
}

func (stream *streamText) finish() error {
	if stream.tags.closing != "" {
		return errors.New("AI stream ended with an unclosed reasoning tag")
	}
	stream.emit(stream.tags.pending)
	stream.tags.pending = ""
	return nil
}

type thinkTagSplitter struct {
	pending string
	closing string
	body    bool
}

func (split *thinkTagSplitter) push(delta string) (text, reasoning string) {
	if split.body {
		return delta, ""
	}
	split.pending += delta
	if split.closing == "" {
		trimmed := strings.TrimLeft(split.pending, " \t\r\n")
		for _, tag := range []string{"think", "thinking"} {
			opening := "<" + tag + ">"
			if strings.HasPrefix(trimmed, opening) {
				split.pending = trimmed[len(opening):]
				split.closing = "</" + tag + ">"
				break
			}
			if strings.HasPrefix(opening, trimmed) {
				return "", ""
			}
		}
		if split.closing == "" {
			// Tags inside ordinary Markdown, fenced code, and inline code stay literal.
			split.body = true
			text, split.pending = split.pending, ""
			return text, ""
		}
	}
	if index := strings.Index(split.pending, split.closing); index >= 0 {
		reasoning = split.pending[:index]
		text, split.pending = split.pending[index+len(split.closing):], ""
		split.closing, split.body = "", true
		return text, reasoning
	}
	keep := 0
	for n := min(len(split.pending), len(split.closing)-1); n > 0; n-- {
		if strings.HasSuffix(split.pending, split.closing[:n]) {
			keep = n
			break
		}
	}
	end := len(split.pending) - keep
	reasoning, split.pending = split.pending[:end], split.pending[end:]
	return "", reasoning
}
