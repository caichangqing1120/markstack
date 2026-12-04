//go:build ignore

package main

import (
	"fmt"
	"os"

	"github.com/vivaui/viva/tools/appbundle"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/zip-macos-app.go APP_PATH ZIP_PATH")
		os.Exit(2)
	}
	if err := appbundle.Zip(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
