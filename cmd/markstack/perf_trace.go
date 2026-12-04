package main

import (
	"fmt"
	"os"
	"time"
)

var perfTraceEnabled = os.Getenv("MARKSTACK_PERF_TRACE") == "1"

func perfTraceStart() time.Time {
	if !perfTraceEnabled {
		return time.Time{}
	}
	return time.Now()
}

func perfTracePhase(phase string, start time.Time, detail string) {
	if !perfTraceEnabled || start.IsZero() {
		return
	}
	elapsed := time.Since(start)
	if elapsed < 100*time.Microsecond {
		return
	}
	if detail != "" {
		fmt.Fprintf(os.Stderr, "[markstack-perf] %-22s %8.3fms  %s\n", phase, float64(elapsed)/float64(time.Millisecond), detail)
		return
	}
	fmt.Fprintf(os.Stderr, "[markstack-perf] %-22s %8.3fms\n", phase, float64(elapsed)/float64(time.Millisecond))
}
