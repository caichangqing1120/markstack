package main

import (
	"runtime"
	"strings"

	"markstack/internal/keybindings"
)

func (state *model) keybindingLabel(action keybindings.Action) string {
	chords := state.preferences.Shortcuts.Chords(action)
	if len(chords) == 0 {
		return ""
	}
	keys := chords[0].Keycaps(nil)
	if runtime.GOOS == "darwin" {
		return strings.Join(keys, "")
	}
	return strings.Join(keys, "+")
}

func (state *model) keybindingHint(label string, action keybindings.Action) string {
	if shortcut := state.keybindingLabel(action); shortcut != "" {
		return label + " · " + shortcut
	}
	return label
}

func formatCommandAction(command formatCommand) keybindings.Action {
	switch command {
	case cmdParagraph:
		return keybindings.FormatParagraph
	case cmdHeading1, cmdHeading2, cmdHeading3, cmdHeading4, cmdHeading5, cmdHeading6:
		return keybindings.FormatHeading1 + keybindings.Action(command-cmdHeading1)
	case cmdPromote:
		return keybindings.FormatHeadingPromote
	case cmdDemote:
		return keybindings.FormatHeadingDemote
	case cmdQuote:
		return keybindings.FormatQuote
	case cmdBullet:
		return keybindings.FormatBullet
	case cmdOrdered:
		return keybindings.FormatOrdered
	case cmdTask:
		return keybindings.FormatTask
	case cmdIndent:
		return keybindings.ListIndent
	case cmdOutdent:
		return keybindings.ListOutdent
	case cmdToggleTask:
		return keybindings.FormatTaskToggle
	case cmdCodeBlock:
		return keybindings.FormatCodeBlock
	case cmdMathBlock:
		return keybindings.FormatMathBlock
	case cmdTable:
		return keybindings.FormatTable
	case cmdRule:
		return keybindings.FormatRule
	case cmdBold:
		return keybindings.FormatBold
	case cmdItalic:
		return keybindings.FormatItalic
	case cmdUnderline:
		return keybindings.FormatUnderline
	case cmdInlineCode:
		return keybindings.FormatInlineCode
	case cmdLink:
		return keybindings.FormatLink
	case cmdClear:
		return keybindings.FormatClear
	case cmdStrike:
		return keybindings.FormatStrike
	case cmdHighlight:
		return keybindings.FormatHighlight
	case cmdImage:
		return keybindings.FormatImage
	case cmdSave:
		return keybindings.FileSave
	}
	return keybindings.None
}
