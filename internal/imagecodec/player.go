package imagecodec

import "time"

// Player belongs to a viewport, not to a document. The host paints only
// visible bitmaps and schedules the earliest requested wakeup. There are
// no recurring timers or decoder goroutines in a player.
type Player struct {
	items  map[uint64]*playback
	serial uint64
	now    time.Time
	reduce bool
}
type playback struct {
	clip         *Animation
	bound, shown uint64
	last         time.Time
	elapsed      time.Duration
}

func (p *Player) Begin(now time.Time, reduce bool) {
	p.now, p.reduce = now, reduce
	p.serial++
}
func (p *Player) Bind(id uint64, a *Animation) {
	if a == nil || id == 0 {
		return
	}
	if p.items == nil {
		p.items = make(map[uint64]*playback)
	}
	cursor := p.items[id]
	if cursor == nil || cursor.clip != a {
		cursor = &playback{clip: a}
		p.items[id] = cursor
	}
	cursor.bound = p.serial
}
func (p *Player) Show(id uint64) (Preview, time.Duration, bool) {
	cursor := p.items[id]
	if p.reduce || cursor == nil || cursor.bound != p.serial {
		return Preview{}, 0, false
	}
	if cursor.shown != p.serial {
		if cursor.shown != 0 && cursor.shown+1 == p.serial {
			cursor.elapsed += max(0, p.now.Sub(cursor.last))
		}
		cursor.shown, cursor.last = p.serial, p.now
	}
	frame, index, wait := cursor.clip.At(cursor.elapsed)
	// Distinct stable IDs let the native texture cache reuse a frame on loop.
	frameID := id + uint64(index)*0x9e3779b97f4a7c15
	if frameID == 0 {
		frameID = ^uint64(0)
	}
	return Preview{Pixels: frame, ID: frameID}, wait, true
}
func (p *Player) End() {
	for id, cursor := range p.items {
		if cursor.bound != p.serial {
			delete(p.items, id)
		}
	}
}
