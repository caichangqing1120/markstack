//go:build ignore

package main

import (
	"log"
	"markstack/internal/documenticon"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: document-icon OUTPUT.icns")
	}
	data, err := documenticon.ICNS()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(os.Args[1], data, 0644); err != nil {
		log.Fatal(err)
	}
}
