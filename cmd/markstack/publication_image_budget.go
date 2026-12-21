package main

import (
	"unsafe"

	"markstack/internal/docir"
)

// publicationImageRetentionLimit caps the cumulative raw and normalized image
// bytes a single publication build may retain in its shared snapshot and frozen
// IR cache. It is a retention budget only: the legacy 32 MiB export quota in
// exporthtml decides which images are accepted, so exceeding this budget never
// drops or degrades an image from the rendered output. It only stops retaining
// bytes and prevents freezing the IR cache.
const publicationImageRetentionLimit = 32 << 20

// testPublicationImageBudgetLimit overrides publicationImageRetentionLimit when
// positive. Production builds leave it zero.
var testPublicationImageBudgetLimit int

// publicationImageBudget charges distinct image byte slices against a fixed
// limit. Shared slices (aliases, repeated references, re-encoded assets that
// reuse the loaded slice) are charged once by backing array identity.
type publicationImageBudget struct {
	limit    int
	used     int
	exceeded bool
	charged  map[*byte]int
}

func newPublicationImageBudget() *publicationImageBudget {
	limit := publicationImageRetentionLimit
	if testPublicationImageBudgetLimit > 0 {
		limit = testPublicationImageBudgetLimit
	}
	return &publicationImageBudget{limit: limit, charged: make(map[*byte]int)}
}

// charge records data against the budget. It returns false when retaining the
// slice would exceed the limit and marks the budget exceeded so the build
// releases its frozen cache. Callers still serve the bytes to the current
// render, so image selection stays governed by the export quota alone.
func (budget *publicationImageBudget) charge(data []byte) bool {
	if budget == nil || len(data) == 0 {
		return true
	}
	ptr := unsafe.SliceData(data)
	previous := budget.charged[ptr]
	if previous >= len(data) {
		return true
	}
	if budget.used+len(data)-previous > budget.limit {
		budget.exceeded = true
		return false
	}
	budget.charged[ptr] = len(data)
	budget.used += len(data) - previous
	return true
}

// Charge implements exporthtml.ImageRetentionBudget.
func (budget *publicationImageBudget) Charge(data []byte) bool { return budget.charge(data) }

// publicationRetainedBytes counts the distinct image byte slices retained by a
// frozen cache across its byte table and shared IR assets.
func publicationRetainedBytes(loadBytes map[string][]byte, assets map[string]docir.ImageAsset) int {
	seen := make(map[*byte]int, len(loadBytes)+len(assets))
	total := 0
	add := func(data []byte) {
		if len(data) == 0 {
			return
		}
		ptr := unsafe.SliceData(data)
		if previous := seen[ptr]; len(data) > previous {
			total += len(data) - previous
			seen[ptr] = len(data)
		}
	}
	for _, data := range loadBytes {
		add(data)
	}
	for _, asset := range assets {
		add(asset.Data)
	}
	return total
}
