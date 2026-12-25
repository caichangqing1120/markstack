package chromestate

// SetTabViewport follows the active tab when the available space or selection
// changes. A repaint alone must not snap a manually scrolled strip back.
func (s *State[M, ID]) SetTabViewport(count, active, capacity int) {
	last := max(0, count-capacity)
	if capacity <= 0 {
		last = 0
	}
	if active != s.TabLastActive || capacity != s.TabVisibleCap {
		s.TabStart = min(active, max(s.TabStart, active-capacity+1))
	}
	s.TabStart = max(0, min(s.TabStart, last))
	s.TabVisibleCap, s.TabLastActive = capacity, active
}

// PanTabs applies one wheel or button step without changing the active tab.
func (s *State[M, ID]) PanTabs(count int, delta float32) bool {
	if s.TabVisibleCap <= 0 || delta == 0 {
		return false
	}
	old := s.TabStart
	if delta > 0 {
		s.TabStart = min(max(0, count-s.TabVisibleCap), old+1)
	} else {
		s.TabStart = max(0, old-1)
	}
	return old != s.TabStart
}

// Panes stores the user's preferred widths independently from the actual
// space in the current frame. An outline and a chat share the right slot.
type Panes struct {
	Sidebar, Outline, OutlineInSidebar    bool
	RightPane                             string
	SidebarWidth, OutlineWidth, ChatWidth float32
}

func sidebarWidth(viewport, preferred float32) float32 {
	return min(max(190, preferred), min(420, max(190, viewport-500)))
}

func rightWidth(remaining, preferred float32, chat bool) float32 {
	if chat {
		return min(max(260, preferred), min(480, remaining-300))
	}
	return min(max(160, preferred), min(360, remaining-500))
}

func (p Panes) Widths(viewport float32, chat bool) (left, right float32) {
	if p.Sidebar {
		preferred := p.SidebarWidth
		if preferred == 0 {
			preferred = min(280, max(224, viewport*0.18))
		}
		left = sidebarWidth(viewport, preferred)
	}
	remaining := viewport - left
	if !p.Outline || p.OutlineInSidebar && p.RightPane == "outline" || remaining <= 620 || !chat && remaining <= 770 {
		return left, 0
	}
	preferred, fallback := p.OutlineWidth, float32(184)
	if chat {
		preferred, fallback = p.ChatWidth, 320
	}
	if preferred == 0 {
		preferred = fallback
	}
	return left, rightWidth(remaining, preferred, chat)
}

func (p *Panes) ResizeSidebar(viewport, preferred float32) {
	p.SidebarWidth = sidebarWidth(viewport, preferred)
}

func (p *Panes) ResizeRight(remaining, preferred float32, chat bool) {
	if chat {
		p.ChatWidth = rightWidth(remaining, preferred, true)
	} else {
		p.OutlineWidth = rightWidth(remaining, preferred, false)
	}
}
