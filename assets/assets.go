package assets

import (
	_ "embed"
	"sync"

	"markstack/cmd/markstack/vivaapp"
)

//go:embed markstack-icon.png
var iconPNG []byte

var WindowIcon = sync.OnceValue(func() vivaapp.WindowIcon {
	icon, err := vivaapp.DecodeFit(iconPNG, 512)
	if err != nil {
		panic(err)
	}
	return icon
})
