package main

import (
	"fmt"
	"os"
	"path/filepath"

	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRefillGroupDoesNotPartiallyUndoAtCapacity(test *testing.T) {
	for _, count := range []int{255, 256, 257} {
		for _, route := range []string{"active", "source", "tab"} {
			test.Run(fmt.Sprintf("%d/%s", count, route), func(context *testing.T) {
				const prefix = "First\r\n\r\n"
				const suffix = "\r\n\r\nLast\r\n"
				state, driver, filename, original := renderedSourceCollisionFixture(context, "First\n\nSolo\n\nLast\n", false, 1200)
				owner, index := state.session.Current(), state.session.Active
				clickID(context, driver, renderedRows.At(1))
				shortcut := func(character rune) {
					context.Helper()
					if _, err := driver.ShortcutChord(primaryModifier(), character); err != nil {
						context.Fatal(err)
					}
				}
				shortcut('a')
				if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
					context.Fatal(err)
				}
				empty := prefix + suffix
				if owner.Text() != empty {
					context.Fatalf("clear left %q", owner.Text())
				}
				for range count {
					if err := driver.Type("x"); err != nil {
						context.Fatal(err)
					}
				}
				filled := prefix + strings.Repeat("x", count) + suffix
				if owner.Text() != filled {
					context.Fatal("unexpected source before layout navigation")
				}
				switch route {
				case "source":
					clickID(context, driver, editModeID)
					clickID(context, driver, renderedModeID)
				case "tab":
					neighbor := filepath.Join(context.TempDir(), "neighbor.txt")
					if err := os.WriteFile(neighbor, []byte("neighbor\r\n"), 0600); err != nil {
						context.Fatal(err)
					}
					if !state.openFile(neighbor) {
						context.Fatal(state.message)
					}
					state.invalidator.Invalidate()
					if err := driver.Pump(); err != nil {
						context.Fatal(err)
					}
					clickID(context, driver, tabRows.At(index))
					if state.mode != renderedMode {
						clickID(context, driver, renderedModeID)
					}
				}
				if state.session.Current() != owner || owner.Text() != filled {
					context.Fatal("navigation changed the editing target or source")
				}
				shortcut('z')
				actual := owner.Text()
				if actual != empty {
					context.Fatalf("partial or missing undo: %d characters remain of %d; status %q", len(actual)-len(empty), count, state.message)
				}
				if actual == empty {
					shortcut('y')
					if owner.Text() != filled {
						context.Fatalf("redo did not restore the group: %d characters remain of %d", len(owner.Text())-len(empty), count)
					}
				}
				if stored, err := os.ReadFile(filename); err != nil || string(stored) != string(original) {
					context.Fatalf("history wrote source before Save: %v", err)
				}
			})
		}
	}
}
