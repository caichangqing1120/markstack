package icons

import (
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestDocumentAndFolderSilhouettes(t *testing.T) {
	for _, family := range []struct {
		name    string
		base    gfx.Icon
		related []gfx.Icon
	}{
		{"page", FileText, []gfx.Icon{FilePlus2, FileInput, FileDown, FileType2, FileCode2}},
		{"folder", Folder, []gfx.Icon{FolderPlus, FolderInput, FolderX}},
	} {
		t.Run(family.name, func(t *testing.T) {
			outline := family.base.Contours()[0].Commands
			for i, icon := range family.related {
				paths := icon.Contours()
				if len(paths) < 2 || !reflect.DeepEqual(paths[0].Commands, outline) {
					t.Errorf("variant %d should keep the family outline and add its own detail", i)
				}
				for _, other := range family.related[:i] {
					if reflect.DeepEqual(icon, other) {
						t.Errorf("variant %d duplicates an earlier action", i)
					}
				}
			}
		})
	}
}
