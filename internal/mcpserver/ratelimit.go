package mcpserver

import (
	"encoding/json"
	"sync"
	"time"
)

type tokenBucket struct {
	capacity float64
	perSec   float64
	mu       sync.Mutex
	tokens   float64
	last     time.Time
}

func (bucket *tokenBucket) allow() bool {
	bucket.mu.Lock()
	defer bucket.mu.Unlock()
	now := time.Now()
	if bucket.last.IsZero() {
		bucket.tokens = bucket.capacity
	} else {
		bucket.tokens = min(bucket.capacity, bucket.tokens+now.Sub(bucket.last).Seconds()*bucket.perSec)
	}
	bucket.last = now
	if bucket.tokens < 1 {
		return false
	}
	bucket.tokens--
	return true
}

func expensiveRequest(request Request) bool {
	if request.Method != "tools/call" || len(request.ID) == 0 {
		return false
	}
	var params struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(request.Params, &params) != nil {
		return false
	}
	switch params.Name {
	case "search_workspace", "get_backlinks", "scan_orphan_images":
		return true
	default:
		return false
	}
}
