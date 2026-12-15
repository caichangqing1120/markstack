//go:build ignore

// Release builds supply a prebuilt EXE so they can set the updater's linker
// flags. Viva only adds Windows resources to executables it builds itself.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/tools/manifest"
	"github.com/vivaui/viva/tools/winpkg"
	"github.com/vivaui/viva/tools/winres"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: patch-windows-program PATH/markstack.exe")
	}
	program := os.Args[1]
	config, err := manifest.Load(filepath.Dir(program))
	if err != nil {
		log.Fatal(err)
	}
	icon, _, err := winpkg.LoadIcon(config.Path(config.App.Icon))
	if err != nil {
		log.Fatal(err)
	}
	exe, err := os.ReadFile(program)
	if err != nil {
		log.Fatal(err)
	}
	patched, err := winres.Patch(exe, icon, winres.Info{
		Name: config.App.Name, Description: config.App.Name, File: filepath.Base(program),
		Version: config.App.Version, Publisher: config.Windows.Publisher,
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(program, patched, 0755); err != nil {
		log.Fatal(err)
	}
}
