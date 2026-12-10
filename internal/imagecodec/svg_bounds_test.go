package imagecodec

import (
	"errors"
	"testing"
)

func TestSVGRejectsNonFiniteDerivedViewportBeforeRasterAllocation(t *testing.T) {
	root, err := parseStaticSVG([]byte(`<svg width="100" height="100" viewBox="0 0 1e-320 1e-320"><path d="M0 0L1 1"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svgViewport(root); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("non-finite viewport transform accepted: %v", err)
	}
}
