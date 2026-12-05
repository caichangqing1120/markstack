package editproposal

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type SourceKind string

const (
	SourceMCP         SourceKind = "mcp"
	SourceAI          SourceKind = "ai"
	SourceMCPResource SourceKind = "mcp_resource"
)

type ApplyMode string

const (
	ModeReplace     ApplyMode = "replace"
	ModeInsertAfter ApplyMode = "insert_after"
)

type Status string

const (
	StatusStreaming Status = "streaming"
	StatusPending   Status = "pending"
	StatusAccepted  Status = "accepted"
	StatusRejected  Status = "rejected"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
	StatusError     Status = "error"
	StatusNotFound  Status = "not_found"
)

type Proposal struct {
	ID           string
	Source       SourceKind
	DocumentID   int
	Generation   uint64
	Path         string
	BaseHash     string
	Start, End   int
	OriginalText string
	ProposedText string
	Mode         ApplyMode
	Summary      string
	Status       Status
	ErrText      string
	CreatedAt    time.Time
}

type ExportRequest struct {
	ID                string
	DocumentID        int
	Generation        uint64
	Path              string
	Format            string
	RelativePath      string
	IncludeTOC        bool
	ShowHeader        bool
	FooterPageNumbers bool
	Preset            string
	Status            Status
	ErrText           string
	CreatedAt         time.Time
}

var (
	ErrInvalidRange    = errors.New("invalid UTF-8 byte range")
	ErrSplitCRLF       = errors.New("range splits a CRLF newline")
	ErrStaleDocument   = errors.New("proposal no longer matches the document")
	ErrQueueFull       = errors.New("proposal queue is full")
	ErrUnsupportedMode = errors.New("unsupported proposal apply mode")
	ErrInvalidProposal = errors.New("proposal ID must be unique and status must be pending or streaming")
)

func ComputeHash(committed string) string {
	hash := sha256.Sum256([]byte(committed))
	return hex.EncodeToString(hash[:])
}

func NormalizeNewlines(value, newline string) string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		value = strings.ReplaceAll(value, "\n", newline)
	}
	return value
}

func ValidateRange(committed string, start, end int) error {
	if start < 0 || start > end || end > len(committed) {
		return ErrInvalidRange
	}
	for _, offset := range [...]int{start, end} {
		if offset < len(committed) && !utf8.RuneStart(committed[offset]) {
			return ErrInvalidRange
		}
		if offset > 0 && offset < len(committed) && committed[offset-1] == '\r' && committed[offset] == '\n' {
			return ErrSplitCRLF
		}
	}
	return nil
}

func TargetRange(committed string, proposal Proposal, mode ApplyMode, newline string) (start, end int, replacement string, err error) {
	if err := ValidateRange(committed, proposal.Start, proposal.End); err != nil {
		return 0, 0, "", err
	}
	if ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		return 0, 0, "", ErrStaleDocument
	}
	switch mode {
	case ModeReplace:
		return proposal.Start, proposal.End, NormalizeNewlines(proposal.ProposedText, newline), nil
	case ModeInsertAfter:
		replacement := NormalizeNewlines(proposal.ProposedText, newline)
		end := proposal.End
		if end > 0 && committed[end-1] != '\n' && committed[end-1] != '\r' {
			replacement = NormalizeNewlines("\n", newline) + replacement
		}
		return end, end, replacement, nil
	default:
		return 0, 0, "", ErrUnsupportedMode
	}
}

type DiffKind uint8

const (
	DiffContext DiffKind = iota
	DiffRemoved
	DiffAdded
)

type DiffLine struct {
	Kind DiffKind
	Text string
}

const diffLineLimit = 400

func BuildLineDiff(before, after string, maxLines int) ([]DiffLine, bool) {
	before, after = NormalizeNewlines(before, "\n"), NormalizeNewlines(after, "\n")
	large := strings.Count(before, "\n") >= diffLineLimit || strings.Count(after, "\n") >= diffLineLimit
	if before == after {
		return nil, large
	}
	if large {
		return summarizeDiff(before, after, maxLines), true
	}
	return windowDiff(lineDiff(splitLines(before), splitLines(after)), maxLines)
}

func splitLines(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, "\n")
}

func lineDiff(before, after []string) []DiffLine {
	lineIDs := make(map[string]int, len(before)+len(after))
	encode := func(lines []string) []int {
		ids := make([]int, len(lines))
		for index, line := range lines {
			id, found := lineIDs[line]
			if !found {
				id = len(lineIDs)
				lineIDs[line] = id
			}
			ids[index] = id
		}
		return ids
	}
	leftIDs, rightIDs := encode(before), encode(after)
	stride := len(after) + 1
	lcs := make([]uint16, (len(before)+1)*stride)
	for left := len(before) - 1; left >= 0; left-- {
		for right := len(after) - 1; right >= 0; right-- {
			offset := left*stride + right
			if leftIDs[left] == rightIDs[right] {
				lcs[offset] = 1 + lcs[offset+stride+1]
			} else {
				lcs[offset] = max(lcs[offset+stride], lcs[offset+1])
			}
		}
	}
	lines := make([]DiffLine, 0, len(before)+len(after))
	for left, right := 0, 0; left < len(before) || right < len(after); {
		switch {
		case left < len(before) && right < len(after) && leftIDs[left] == rightIDs[right]:
			lines = append(lines, DiffLine{DiffContext, before[left]})
			left++
			right++
		case left < len(before) && (right == len(after) || lcs[(left+1)*stride+right] >= lcs[left*stride+right+1]):
			lines = append(lines, DiffLine{DiffRemoved, before[left]})
			left++
		default:
			lines = append(lines, DiffLine{DiffAdded, after[right]})
			right++
		}
	}
	return lines
}

func windowDiff(lines []DiffLine, maxLines int) ([]DiffLine, bool) {
	const context = 3
	maxLines = max(0, maxLines)
	visible := make([]bool, len(lines))
	changed := 0
	for index, line := range lines {
		if line.Kind != DiffContext {
			changed++
			for nearby := max(0, index-context); nearby < min(len(lines), index+context+1); nearby++ {
				visible[nearby] = true
			}
		}
	}
	result := make([]DiffLine, 0, max(0, min(maxLines, len(lines))))
	contextBudget := maxLines - changed
	previous := -1
	truncated := false
	for index, line := range lines {
		if !visible[index] {
			continue
		}
		if len(result) >= maxLines || line.Kind == DiffContext && contextBudget <= 0 {
			truncated = true
			continue
		}
		if previous >= 0 && index > previous+1 && contextBudget > 0 {
			result = append(result, DiffLine{DiffContext, "…"})
			contextBudget--
			previous = index - 1
			if line.Kind == DiffContext && contextBudget == 0 {
				truncated = true
				continue
			}
		}
		if line.Kind == DiffContext {
			contextBudget--
		}
		result = append(result, line)
		previous = index
	}
	return result, truncated
}

func summarizeDiff(before, after string, maxLines int) []DiffLine {
	if maxLines <= 0 {
		return nil
	}
	budget := min(maxLines, 13)
	beforeCount, afterCount := 0, 0
	if before != "" {
		beforeCount = 1 + strings.Count(before, "\n")
	}
	if after != "" {
		afterCount = 1 + strings.Count(after, "\n")
	}
	beforeBudget := min(beforeCount, budget/2)
	afterBudget := min(afterCount, budget-beforeBudget)
	beforeBudget = min(beforeCount, budget-afterBudget)
	var lines []DiffLine
	add := func(value string, count, take int, kind DiffKind) {
		if take == 0 {
			return
		}
		if take == count {
			for _, line := range splitLines(value) {
				lines = append(lines, DiffLine{kind, line})
			}
			return
		}
		head, tail := (take+1)/2, take/2
		for _, line := range strings.SplitN(value, "\n", head+1)[:head] {
			lines = append(lines, DiffLine{kind, line})
		}
		if tail > 0 {
			start := len(value)
			for range tail {
				start = strings.LastIndexByte(value[:start], '\n')
			}
			for _, line := range strings.Split(value[start+1:], "\n") {
				lines = append(lines, DiffLine{kind, line})
			}
		}
	}
	add(before, beforeCount, beforeBudget, DiffRemoved)
	add(after, afterCount, afterBudget, DiffAdded)
	return lines
}

const (
	queueLimit   = 8
	historyLimit = 32
)

type historyEntry struct {
	id     string
	status Status
}

type Queue struct {
	live        map[int][]Proposal
	documents   map[string]int
	history     [historyLimit]historyEntry
	historyNext int
}

func (queue *Queue) Active(docID int) (Proposal, bool) {
	if proposals := queue.live[docID]; len(proposals) > 0 {
		return proposals[0], true
	} else {
		return Proposal{}, false
	}
}

func (queue *Queue) Waiting(docID int) int {
	return max(0, len(queue.live[docID])-1)
}

func (queue *Queue) StreamingID(docID int) string {
	for _, proposal := range queue.live[docID] {
		if proposal.Status == StatusStreaming {
			return proposal.ID
		}
	}
	return ""
}

func (queue *Queue) Enqueue(proposal Proposal) error {
	if proposal.ID == "" || queue.Status(proposal.ID) != StatusNotFound || proposal.Status != StatusPending && proposal.Status != StatusStreaming {
		return ErrInvalidProposal
	}
	prior := ""
	if proposal.Status == StatusStreaming {
		prior = queue.StreamingID(proposal.DocumentID)
	}
	if len(queue.live[proposal.DocumentID]) == queueLimit+1 && prior == "" {
		return ErrQueueFull
	}
	if prior != "" {
		queue.Finish(prior, StatusCancelled)
	}
	if queue.live == nil {
		queue.live = make(map[int][]Proposal)
		queue.documents = make(map[string]int)
	}
	queue.live[proposal.DocumentID] = append(queue.live[proposal.DocumentID], proposal)
	queue.documents[proposal.ID] = proposal.DocumentID
	return nil
}

func (queue *Queue) Status(id string) Status {
	if docID, index := queue.index(id); index >= 0 {
		return queue.live[docID][index].Status
	}
	if id != "" {
		for _, entry := range queue.history {
			if entry.id == id {
				return entry.status
			}
		}
	}
	return StatusNotFound
}

func (queue *Queue) AppendDelta(id, delta string) bool {
	docID, index := queue.index(id)
	if index < 0 || queue.live[docID][index].Status != StatusStreaming {
		return false
	}
	queue.live[docID][index].ProposedText += delta
	return true
}

// ResetDelta clears accumulated streaming text before an automatic retry while
// keeping the proposal in StatusStreaming.
func (queue *Queue) ResetDelta(id string) bool {
	docID, index := queue.index(id)
	if index < 0 || queue.live[docID][index].Status != StatusStreaming {
		return false
	}
	queue.live[docID][index].ProposedText = ""
	return true
}

func (queue *Queue) MarkPending(id string) (Proposal, bool) {
	docID, index := queue.index(id)
	if index < 0 || queue.live[docID][index].Status != StatusStreaming {
		return Proposal{}, false
	}
	queue.live[docID][index].Status = StatusPending
	return queue.live[docID][index], true
}

func (queue *Queue) UpdateProposal(id string, mutate func(*Proposal)) (Proposal, bool) {
	docID, index := queue.index(id)
	if index < 0 || mutate == nil {
		return Proposal{}, false
	}
	mutate(&queue.live[docID][index])
	return queue.live[docID][index], true
}

func (queue *Queue) Finish(id string, status Status) bool {
	switch status {
	case StatusAccepted, StatusRejected, StatusCancelled, StatusExpired, StatusError:
	default:
		return false
	}
	docID, index := queue.index(id)
	if index < 0 {
		return false
	}
	delete(queue.documents, id)
	if proposals := queue.live[docID]; len(proposals) == 1 {
		delete(queue.live, docID)
	} else {
		queue.live[docID] = slices.Delete(proposals, index, index+1)
	}
	queue.history[queue.historyNext] = historyEntry{id, status}
	queue.historyNext = (queue.historyNext + 1) % historyLimit
	return true
}

func (queue *Queue) index(id string) (docID, index int) {
	docID, found := queue.documents[id]
	if !found {
		return 0, -1
	}
	return docID, slices.IndexFunc(queue.live[docID], func(proposal Proposal) bool { return proposal.ID == id })
}
