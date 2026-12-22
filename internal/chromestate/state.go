// Package chromestate holds pure Go UI state machines shared by the desktop
// shell: view-mode lock memory, wheel zoom throttling, command frequency and
// reading selection. It has no Viva or cmd/markstack dependency.
package chromestate

import (
	"slices"
	"time"
)

// ViewMode identifies one of the editor's four view modes. It is a string
// alias so shell code can keep zero-change aliases and generic state types.
type ViewMode = string

const (
	ViewEdit     ViewMode = "edit"
	ViewRendered ViewMode = "rendered"
	ViewSplit    ViewMode = "split"
	ViewRead     ViewMode = "read"
)

// State holds the chrome popover state that is pure state, throttling and
// frequency accounting.
type State[M ~string, ID comparable] struct {
	CommandUses map[ID]int

	EncodingFailureID int

	FontWheelDelta float32
	FontWheelUI    bool
	FontWheelLast  time.Time
	FontWheelStep  time.Time
	FontWheelClock func() time.Time

	PreferredMarkdownMode    M
	SourceReturn             map[any]M
	ModeBeforeLock           M
	HasModeBeforeLock        bool
	HasPreferredMarkdownMode bool
	ForcedSourceMode         bool

	TabStart         int
	TabVisibleCap    int
	TabLastActive    int
	QuietChrome      bool
	LastChromeWake   time.Time
	ScrollTopY       float32
	InPaperTOCHidden bool
}

// NoteCommand records one command palette execution.
func (s *State[M, ID]) NoteCommand(id ID) {
	if s.CommandUses == nil {
		s.CommandUses = make(map[ID]int)
	}
	s.CommandUses[id]++
}

// Uses returns the recorded frequency of id.
func (s *State[M, ID]) Uses(id ID) int { return s.CommandUses[id] }

// OrderFrequent returns ids whose frequency is at least 2, sorted by descending
// frequency with ties kept in input order.
func (s *State[M, ID]) OrderFrequent(ids []ID) []ID {
	frequent := make([]ID, 0, len(ids))
	for _, id := range ids {
		if s.CommandUses[id] >= 2 {
			frequent = append(frequent, id)
		}
	}
	slices.SortStableFunc(frequent, func(a, b ID) int {
		return s.CommandUses[b] - s.CommandUses[a]
	})
	return frequent
}

// RememberSourceReturn records the mode that the source toggle entered source
// mode from for an open document.
func (s *State[M, ID]) RememberSourceReturn(doc any, mode M) {
	if s.SourceReturn == nil {
		s.SourceReturn = make(map[any]M)
	}
	s.SourceReturn[doc] = mode
}

// SourceReturnMode looks up a previously remembered return mode.
func (s *State[M, ID]) SourceReturnMode(doc any) (M, bool) {
	mode, ok := s.SourceReturn[doc]
	return mode, ok
}

// ForgetSourceReturn removes a document's remembered return mode.
func (s *State[M, ID]) ForgetSourceReturn(doc any) { delete(s.SourceReturn, doc) }

// KeepSourceReturn drops records for documents no longer open.
func (s *State[M, ID]) KeepSourceReturn(open []any) {
	for doc := range s.SourceReturn {
		if !slices.Contains(open, doc) {
			delete(s.SourceReturn, doc)
		}
	}
}

// RememberModeBeforeLock stores the mode active before entering a locked read
// mode so leaving it can restore the previous view.
func (s *State[M, ID]) RememberModeBeforeLock(mode M) {
	s.ModeBeforeLock, s.HasModeBeforeLock = mode, true
}

// RestoreModeBeforeLock returns the remembered mode when present.
func (s *State[M, ID]) RestoreModeBeforeLock() (M, bool) {
	if !s.HasModeBeforeLock {
		var zero M
		return zero, false
	}
	return s.ModeBeforeLock, true
}

// StepZoomWheel applies the wheel-zoom throttle and returns +1/-1 when a zoom
// step should happen, or 0 while accumulating/cooldown/blocked. A precise
// trackpad accumulates deltas until |sum| reaches 36px, resets on reversal or
// after 250ms of inactivity, and enforces a 120ms step cooldown.
func (s *State[M, ID]) StepZoomWheel(uiZoom bool, deltaY float32, precise, blocked bool, now func() time.Time) int {
	if s.FontWheelUI != uiZoom {
		s.FontWheelUI = uiZoom
		s.FontWheelDelta = 0
		s.FontWheelStep = time.Time{}
	}
	if blocked {
		s.FontWheelDelta = 0
		return 0
	}
	if deltaY == 0 {
		return 0
	}
	if precise {
		const threshold = 36
		current := s.now(now)
		if current.Sub(s.FontWheelLast) > 250*time.Millisecond || s.FontWheelDelta*deltaY < 0 {
			s.FontWheelDelta = 0
		}
		s.FontWheelLast = current
		s.FontWheelDelta += deltaY
		if s.FontWheelDelta > -threshold && s.FontWheelDelta < threshold {
			return 0
		}
		s.FontWheelDelta = 0
		if current.Sub(s.FontWheelStep) < 120*time.Millisecond {
			return 0
		}
		s.FontWheelStep = current
	}
	s.FontWheelDelta = 0
	if deltaY > 0 {
		return -1
	}
	return 1
}

func (s *State[M, ID]) now(clock func() time.Time) time.Time {
	if s.FontWheelClock != nil {
		return s.FontWheelClock()
	}
	if clock != nil {
		return clock()
	}
	return time.Now()
}
