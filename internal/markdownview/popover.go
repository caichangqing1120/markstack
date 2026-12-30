package markdownview

// PlacePopover returns x,y for a floating card that avoids an active rect.
func PlacePopover(ax, ay, aw, ah, rx, ry, rw, rh, vw, vh, w, h float32) (float32, float32) {
	x := ax
	if x < 6 {
		x = 6
	}
	if x > vw-w-6 {
		x = vw - w - 6
	}
	y := ay + ah + 5
	if rw <= 0 || rh <= 0 || x >= rx+rw || x+w <= rx || y >= ry+rh || y+h <= ry {
		return x, y
	}
	right, left := rx+rw+12, rx-w-12
	if right+w <= vw-6 {
		x = right
	} else if left >= 6 {
		x = left
	} else {
		below, above := ry+rh+8, ry-h-8
		if below+h <= vh-6 {
			y = below
		} else if above >= 6 {
			y = above
		}
	}
	return x, y
}
