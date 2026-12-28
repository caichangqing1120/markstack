package markdownmedia

import (
	"context"

	"markstack/internal/imagecodec"
)

// ReferenceImages loads a bounded batch off the UI thread. Remote references
// stay as labels; opening a second view never grants access to the network.
func (a Access) ReferenceImages(ctx context.Context, destinations []string, remaining int) map[string]imagecodec.Preview {
	out := make(map[string]imagecodec.Preview)
	for _, dest := range destinations {
		if ctx.Err() != nil || remaining <= 0 {
			break
		}
		if _, ok := out[dest]; ok || dest == "" || IsRemoteImage(dest) {
			continue
		}
		data, _, err := a.ResolveImage(dest, false)
		if err != nil {
			continue
		}
		w, h, err := imagecodec.ProbeDimensions(data)
		if err != nil || !imagecodec.ValidDimensions(w, h) || w > remaining/4/h || ctx.Err() != nil {
			continue
		}
		decoded, err := imagecodec.DecodePreview(data)
		if err != nil || len(decoded.Pix) > remaining {
			continue
		}
		remaining -= len(decoded.Pix)
		out[dest] = decoded
	}
	return out
}
