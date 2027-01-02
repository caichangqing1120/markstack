package markdownview

// FitTableColumns fits the natural widths to the available space. Pinned
// widths keep columns stable while the active cell text changes.
func FitTableColumns(columns []float32, width float32, equal bool, pinned []float32) float32 {
	var total float32
	for _, column := range columns {
		total += column
	}
	if len(pinned) == len(columns) && len(pinned) > 0 {
		copy(columns, pinned)
	} else if equal {
		for index := range columns {
			columns[index] = max(66, width/float32(len(columns)))
		}
	} else if total > width {
		remaining, free := width, len(columns)
		fixed := make([]bool, len(columns))
		for free > 0 {
			share, changed := remaining/float32(free), false
			for index, column := range columns {
				if !fixed[index] && column <= share {
					fixed[index], changed = true, true
					remaining -= column
					free--
				}
			}
			if !changed {
				break
			}
		}
		for index := range columns {
			if !fixed[index] {
				columns[index] = max(66, remaining/float32(free))
			}
		}
	} else if total < width {
		scale := width / total
		for index := range columns {
			columns[index] *= scale
		}
	}
	total = 0
	for _, column := range columns {
		total += column
	}
	return total
}
