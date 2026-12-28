package session

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/keybindings"
)

// Template profiles can include reusable HTML fragments. Local reference
// documents and stylesheets are stored by path, outside this limit.
const maxPreferencesBytes = 512 << 10

const (
	MinFontSize               = 12
	DefaultFontSize           = 16
	MaxFontSize               = 32
	MinUISize                 = 11
	DefaultUISize             = 13
	MaxUISize                 = 18
	CurrentPreferencesVersion = 5
)

// LabsFlags gates experimental or non-core features behind opt-in toggles.
// All flags default to false so new users start with a focused writing workspace.
type LabsFlags struct {
	Graph           bool `json:"graph,omitempty"`
	GhostText       bool `json:"ghostText,omitempty"`
	MCPServer       bool `json:"mcpServer,omitempty"`
	CSVGrid         bool `json:"csvGrid,omitempty"`
	FocusTimer      bool `json:"focusTimer,omitempty"`
	ManuscriptAudit bool `json:"manuscriptAudit,omitempty"`
}

var (
	ErrCorruptPreferences    = errors.New("preferences are corrupt")
	ErrUnsafePreferencesPath = errors.New("preferences path is unsafe")
)

type Preferences struct {
	ExportTemplates          *ExportLibrary        `json:"exportTemplates,omitempty"`
	Version                  int                   `json:"version"`
	Dark                     bool                  `json:"dark"`
	AppearanceMode           string                `json:"appearanceMode,omitempty"`
	AutoSave                 bool                  `json:"autoSave"`
	TypewriterMode           bool                  `json:"typewriterMode,omitempty"`
	FocusMode                bool                  `json:"focusMode,omitempty"`
	HideFormatBar            bool                  `json:"hideFormatBar,omitempty"`
	ShowTitleExt             bool                  `json:"showTitleExt,omitempty"`
	HideCodeLineNumbers      bool                  `json:"hideCodeLineNumbers,omitempty"`
	DisableCodeWrap          bool                  `json:"disableCodeWrap,omitempty"`
	SourceSize               int                   `json:"sourceSize"`
	ReadingSize              int                   `json:"readingSize"`
	LineSpacing              string                `json:"lineSpacing,omitempty"`
	EditorWidth              string                `json:"editorWidth,omitempty"`
	ReadingTheme             string                `json:"readingTheme"`
	Language                 string                `json:"language"`
	UITextSize               string                `json:"uiTextSize"`
	UIZoom                   int                   `json:"uiZoom,omitempty"`
	ShowTabNumbers           bool                  `json:"showTabNumbers"`
	AlwaysShowTabs           bool                  `json:"alwaysShowTabs,omitempty"`
	StartupBehavior          string                `json:"startupBehavior,omitempty"`
	AutoSaveOnBlur           bool                  `json:"autoSaveOnBlur,omitempty"`
	ExternalChangePolicy     string                `json:"externalChangePolicy,omitempty"`
	SingleDocumentMode       bool                  `json:"singleDocumentMode,omitempty"`
	SidebarWidth             int                   `json:"sidebarWidth,omitempty"`
	OutlineAutoOpen          bool                  `json:"outlineAutoOpen,omitempty"`
	OutlineInSidebar         bool                  `json:"outlineInSidebar,omitempty"`
	OpenExternalInReadMode   bool                  `json:"openExternalInReadMode,omitempty"`
	DisableQuietChrome       bool                  `json:"disableQuietChrome,omitempty"`
	HideNavigationExtensions bool                  `json:"hideNavigationExtensions,omitempty"`
	PruneEmptyFolders        bool                  `json:"pruneEmptyFolders,omitempty"`
	UnorderedListStyle       string                `json:"unorderedListStyle,omitempty"`
	OrderedListStyle         string                `json:"orderedListStyle,omitempty"`
	TableAutoWidth           bool                  `json:"tableAutoWidth"`
	CodeTabSize              int                   `json:"codeTabSize"`
	NewFileNewline           string                `json:"newFileNewline,omitempty"`
	DisableSelectionWrap     bool                  `json:"disableSelectionWrap,omitempty"`
	CloseBehavior            string                `json:"closeBehavior,omitempty"`
	AllowRemoteImages        bool                  `json:"allowRemoteImages,omitempty"`
	ExportCachedRemoteImages bool                  `json:"exportCachedRemoteImages,omitempty"`
	AutoCheckUpdates         bool                  `json:"autoCheckUpdates"`
	AutoUpdate               bool                  `json:"autoUpdate,omitempty"`
	UpdateChannel            string                `json:"updateChannel,omitempty"`
	UpdateSource             string                `json:"updateSource,omitempty"`
	PDFHeader                bool                  `json:"pdf_header"`
	PDFFooter                bool                  `json:"pdf_footer"`
	HidePDFTOC               bool                  `json:"hidePdfToc,omitempty"`
	PDFEmojiFallback         bool                  `json:"pdfEmojiFallback,omitempty"`
	PDFDisableSystemSerif    bool                  `json:"pdfDisableSystemSerif,omitempty"`
	PDFPreset                string                `json:"pdf_preset"`
	RichCopyTheme            string                `json:"richCopyTheme,omitempty"`
	ExportTheme              string                `json:"exportTheme,omitempty"`
	HTMLExportFollowFonts    bool                  `json:"htmlExportFollowFonts,omitempty"`
	BodyFont                 string                `json:"bodyFont,omitempty"`
	UIFontFamily             string                `json:"uiFontFamily,omitempty"`
	BodyFontFamily           string                `json:"bodyFontFamily,omitempty"`
	CodeFontFamily           string                `json:"codeFontFamily,omitempty"`
	CodeSize                 int                   `json:"codeSize,omitempty"`
	WikiLinkStyle            string                `json:"wikiLinkStyle,omitempty"`
	CJKVisualSpacing         bool                  `json:"cjkVisualSpacing,omitempty"`
	PunctCompression         string                `json:"punctCompression,omitempty"`
	AutoPairs                bool                  `json:"autoPairs,omitempty"`
	SmartPunctuation         bool                  `json:"smartPunctuation,omitempty"`
	DisableSpellCheck        bool                  `json:"disableSpellCheck,omitempty"`
	AIGhostText              bool                  `json:"aiGhostText,omitempty"`
	AISendKey                string                `json:"aiSendKey,omitempty"`
	Labs                     LabsFlags             `json:"labs,omitzero"`
	WritingGoalWords         int                   `json:"writingGoalWords,omitempty"`
	WritingGoalMode          string                `json:"writingGoalMode,omitempty"`
	TypographyPanguSpace     bool                  `json:"typographyPanguSpace,omitempty"`
	TypographyQuoteStyle     string                `json:"typographyQuoteStyle,omitempty"`
	Shortcuts                keybindings.Overrides `json:"shortcuts,omitzero"`
	// ShortcutStyle names the shortcut style under the user's own bindings.
	// The default style is not written. A name from a newer version is kept
	// and written back, and the shortcuts use the default style meanwhile.
	ShortcutStyle string `json:"shortcutStyle,omitempty"`
}

// WithShortcutStyle sets the stored style name and the style the shortcuts
// are computed with.
func (state Preferences) WithShortcutStyle(name string) Preferences {
	state.ShortcutStyle = name
	return state.syncShortcutStyle()
}

// syncShortcutStyle makes Shortcuts follow ShortcutStyle. The two fields are
// decoded separately, so the order of the JSON fields does not matter.
func (state Preferences) syncShortcutStyle() Preferences {
	style, _ := keybindings.ParseStyle(state.ShortcutStyle)
	state.Shortcuts = state.Shortcuts.WithStyle(style)
	return state
}

// Normalized applies the same in-memory normalization Load does.
func (state Preferences) Normalized() Preferences { return normalizePreferences(state) }

// Restorable checks preferences read from a backup or a sync the way Load
// checks a file: the version as written must be one this build knows before
// it is migrated, and the migrated result must be valid.
func (state Preferences) Restorable() (Preferences, error) {
	if state.Version < 1 || state.Version > CurrentPreferencesVersion {
		return state, ErrCorruptPreferences
	}
	state = normalizePreferences(state)
	if !validPreferences(state) {
		return state, ErrCorruptPreferences
	}
	return state, nil
}

func DefaultPreferences() Preferences {
	return Preferences{
		Version:        CurrentPreferencesVersion,
		HideFormatBar:  true,
		SourceSize:     DefaultFontSize,
		ReadingSize:    DefaultFontSize,
		LineSpacing:    "standard",
		EditorWidth:    "standard",
		ReadingTheme:   "standard",
		Language:       "system",
		UITextSize:     "medium",
		PDFPreset:      "standard",
		TableAutoWidth: true,
		CodeTabSize:    4,
	}
}

// EffectivePunctCompression returns the normalized CJK punctuation compression mode.
func (state Preferences) EffectivePunctCompression() string {
	if state.PunctCompression == "" {
		return "all"
	}
	return state.PunctCompression
}

// SpellCheckEnabled reports whether Latin spell checking is active (default true).
func (state Preferences) SpellCheckEnabled() bool {
	return !state.DisableSpellCheck
}

func (state Preferences) NewlineForNewFiles() string {
	if state.NewFileNewline == "\r\n" {
		return "\r\n"
	}
	return "\n"
}

func normalizePreferences(state Preferences) Preferences {
	state = state.syncShortcutStyle()
	if state.AIGhostText {
		state.Labs.GhostText = true
		state.AIGhostText = false
	}
	if state.Version < 3 {
		state.HideFormatBar = true
	}
	if state.Version < 5 {
		state.Shortcuts = state.Shortcuts.MigrateV4ToV5()
	}
	if state.Version < CurrentPreferencesVersion {
		state.Version = CurrentPreferencesVersion
	}
	if state.PunctCompression == "all" {
		state.PunctCompression = ""
	}
	if !validUnorderedListStyle(state.UnorderedListStyle) {
		state.UnorderedListStyle = ""
	}
	if !validOrderedListStyle(state.OrderedListStyle) {
		state.OrderedListStyle = ""
	}
	return state
}

func validUnorderedListStyle(style string) bool {
	switch style {
	case "", "disc", "circle", "square", "triangle", "diamond", "star", "dash", "check":
		return true
	default:
		return false
	}
}

func validOrderedListStyle(style string) bool {
	switch style {
	case "", "ordered-dot", "ordered-paren", "lower-dot", "lower-paren", "upper-dot", "upper-paren", "chinese", "chinese-paren":
		return true
	default:
		return false
	}
}

func validReadingTheme(theme string) bool {
	switch theme {
	case "paper", "warm", "mist", "pine", "graphite", "sakura", "amber", "nord",
		"standard", "soft", "github", "parchment", "academic":
		return true
	}
	if slug, ok := strings.CutPrefix(theme, "custom:"); ok && len(slug) >= 1 && len(slug) <= 64 {
		for _, r := range slug {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
				return false
			}
		}
		return true
	}
	return false
}

type PreferencesStore struct{ Path string }

func (store PreferencesStore) Directory() (string, error) {
	root, _, err := store.openRoot(true, nil)
	if err != nil {
		return "", err
	}
	defer root.Close()
	return root.Name(), nil
}

func (store PreferencesStore) Load() (Preferences, error) {
	root, name, err := store.openRoot(false, nil)
	if err != nil || root == nil {
		return DefaultPreferences(), err
	}
	defer root.Close()
	return readPreferences(root, name)
}

func (store PreferencesStore) Save(state Preferences) error { return store.save(state, nil) }

func (store PreferencesStore) save(state Preferences, beforeOpen func()) error {
	if !validPreferences(state) {
		return ErrCorruptPreferences
	}
	state = normalizePreferences(state)
	data, err := json.Marshal(state)
	if err != nil || len(data) > maxPreferencesBytes {
		return ErrCorruptPreferences
	}
	root, name, err := store.openRoot(true, beforeOpen)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := readPreferences(root, name); err != nil {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temporary := ".preferences-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
			return ErrUnsafePreferencesPath
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := root.Rename(temporary, name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	return syncRecoveryDirectory(root)
}

func (store PreferencesStore) openRoot(create bool, beforeOpen func()) (*os.Root, string, error) {
	if store.Path == "" {
		return nil, "", ErrUnsafePreferencesPath
	}
	absolute, err := filepath.Abs(store.Path)
	if err != nil {
		return nil, "", err
	}
	directory, name := filepath.Dir(absolute), filepath.Base(absolute)
	if name == "." || name == string(filepath.Separator) {
		return nil, "", ErrUnsafePreferencesPath
	}
	if create {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return nil, "", err
		}
	}
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, name, nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() || !privateSessionMode(info.Mode()) {
		return nil, "", ErrUnsafePreferencesPath
	}
	if beforeOpen != nil {
		beforeOpen()
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "", ErrUnsafePreferencesPath
	}
	opened, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, "", ErrUnsafePreferencesPath
	}
	openedInfo, err := opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(info, openedInfo) {
		root.Close()
		return nil, "", ErrUnsafePreferencesPath
	}
	return root, name, nil
}

func readPreferences(root *os.Root, name string) (Preferences, error) {
	fallback := DefaultPreferences()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
		return fallback, ErrUnsafePreferencesPath
	}
	if info.Size() > maxPreferencesBytes {
		return fallback, ErrCorruptPreferences
	}
	file, err := root.Open(name)
	if err != nil {
		return fallback, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return fallback, ErrUnsafePreferencesPath
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPreferencesBytes+1))
	if err != nil {
		return fallback, err
	}
	if len(data) > maxPreferencesBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return fallback, ErrCorruptPreferences
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	state := Preferences{Language: fallback.Language, UITextSize: fallback.UITextSize, PDFPreset: fallback.PDFPreset, TableAutoWidth: fallback.TableAutoWidth, CodeTabSize: fallback.CodeTabSize}
	if err := decoder.Decode(&state); err != nil || decoder.Decode(new(any)) != io.EOF {
		return fallback, ErrCorruptPreferences
	}
	if state.LineSpacing == "" {
		state.LineSpacing = fallback.LineSpacing
	}
	if state.EditorWidth == "" {
		state.EditorWidth = fallback.EditorWidth
	}
	if !validPreferences(state) {
		return fallback, ErrCorruptPreferences
	}
	return normalizePreferences(state), nil
}

func validPreferences(state Preferences) bool {
	if !state.ExportTemplates.valid() {
		return false
	}
	return (state.Version >= 1 && state.Version <= CurrentPreferencesVersion) && validFontSize(state.SourceSize) && validFontSize(state.ReadingSize) &&
		(state.AppearanceMode == "" || state.AppearanceMode == "light" || state.AppearanceMode == "dark" || state.AppearanceMode == "system") &&
		validReadingTheme(state.ReadingTheme) &&
		(state.LineSpacing == "standard" || state.LineSpacing == "compact" || state.LineSpacing == "relaxed") &&
		(state.EditorWidth == "standard" || state.EditorWidth == "wide" || state.EditorWidth == "full") &&
		(state.Language == "system" || state.Language == "zh-CN" || state.Language == "zh-TW" || state.Language == "en" || state.Language == "ja" || state.Language == "ko") &&
		(state.UITextSize == "small" || state.UITextSize == "medium" || state.UITextSize == "large") &&
		(state.UIZoom == 0 || state.UIZoom >= MinUISize && state.UIZoom <= MaxUISize) &&
		(state.StartupBehavior == "" || state.StartupBehavior == "restore" || state.StartupBehavior == "blank") &&
		(state.ExternalChangePolicy == "" || state.ExternalChangePolicy == "prompt" || state.ExternalChangePolicy == "auto_reload") &&
		(state.CodeTabSize == 0 || state.CodeTabSize == 2 || state.CodeTabSize == 4) &&
		(state.NewFileNewline == "" || state.NewFileNewline == "\n" || state.NewFileNewline == "\r\n") &&
		(state.CloseBehavior == "" || state.CloseBehavior == "quit" || state.CloseBehavior == "minimize") &&
		(state.SidebarWidth == 0 || state.SidebarWidth >= 190 && state.SidebarWidth <= 420) &&
		validUnorderedListStyle(state.UnorderedListStyle) && validOrderedListStyle(state.OrderedListStyle) &&
		(state.UpdateChannel == "" || state.UpdateChannel == "beta" || state.UpdateChannel == "stable") &&
		(state.UpdateSource == "" || state.UpdateSource == "cnb" || state.UpdateSource == "github") &&
		(state.PDFPreset == "standard" || state.PDFPreset == "compact" || state.PDFPreset == "academic" || state.PDFPreset == "tech" || state.PDFPreset == "official") &&
		(state.RichCopyTheme == "" || state.RichCopyTheme == "classic" || state.RichCopyTheme == "wechat-blue" || state.RichCopyTheme == "editorial" || state.RichCopyTheme == "dark-code" || state.RichCopyTheme == "zhihu" || state.RichCopyTheme == "generic") &&
		(state.PunctCompression == "" || state.PunctCompression == "all" || state.PunctCompression == "edges" || state.PunctCompression == "off") &&
		(state.BodyFont == "" || state.BodyFont == "system" || state.BodyFont == "serif" || state.BodyFont == "mono") &&
		validFontFamily(state.UIFontFamily) && validFontFamily(state.BodyFontFamily) && validFontFamily(state.CodeFontFamily) &&
		(state.CodeSize == 0 || validFontSize(state.CodeSize)) &&
		(state.AISendKey == "" || state.AISendKey == "enter" || state.AISendKey == "primary-enter") &&
		(state.ExportTheme == "" || state.ExportTheme == "publication" || state.ExportTheme == "reading") &&
		(state.WikiLinkStyle == "" || state.WikiLinkStyle == "markdown" || state.WikiLinkStyle == "wikilink") &&
		(state.WritingGoalWords >= 0 && state.WritingGoalWords <= 1000000) &&
		(state.WritingGoalMode == "" || state.WritingGoalMode == "total" || state.WritingGoalMode == "daily") &&
		(state.TypographyQuoteStyle == "" || state.TypographyQuoteStyle == "keep" || state.TypographyQuoteStyle == "curly" || state.TypographyQuoteStyle == "corner") &&
		validShortcutStyleName(state.ShortcutStyle) &&
		state.Shortcuts.Validate() == nil
}

func privateSessionMode(mode os.FileMode) bool {
	return runtime.GOOS == "windows" || mode.Perm()&0077 == 0
}

func (state Preferences) Valid() bool { return validPreferences(state) }

func validFontSize(size int) bool { return size >= MinFontSize && size <= MaxFontSize }

func validFontFamily(family string) bool {
	if len(family) > 96 || family != strings.TrimSpace(family) || !utf8.ValidString(family) {
		return false
	}
	for _, char := range family {
		if char < 0x20 || char == 0x7f {
			return false
		}
	}
	return true
}

// PreferencesSnapshot is the stored preferences at one moment, or the fact
// that there were none, so a failed restore can put them back. A file that
// could not be read as preferences keeps its bytes when they could be read.
type PreferencesSnapshot struct {
	exists bool
	prefs  Preferences
	raw    []byte
	err    error
}

// Preferences is the snapshot's preferences, or the defaults without a file
// or with one that could not be read.
func (snapshot PreferencesSnapshot) Preferences() Preferences {
	if !snapshot.exists || snapshot.err != nil {
		return DefaultPreferences()
	}
	return snapshot.prefs
}

// Unreadable reports why the stored file could not be read as preferences,
// or nil.
func (snapshot PreferencesSnapshot) Unreadable() error { return snapshot.err }

// Exact reports that RestoreSnapshot can put the file back as it was.
func (snapshot PreferencesSnapshot) Exact() bool {
	return !snapshot.exists || snapshot.err == nil || snapshot.raw != nil
}

// Snapshot reads the stored preferences for a later RestoreSnapshot. A file
// that cannot be read as preferences does not fail the snapshot: its reason
// and, when they can be read, its bytes are kept.
func (store PreferencesStore) Snapshot() PreferencesSnapshot {
	root, name, err := store.openRoot(false, nil)
	if err != nil {
		return PreferencesSnapshot{exists: true, err: err}
	}
	if root == nil {
		return PreferencesSnapshot{}
	}
	defer root.Close()
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return PreferencesSnapshot{}
	}
	prefs, err := readPreferences(root, name)
	if err == nil {
		return PreferencesSnapshot{exists: true, prefs: prefs}
	}
	snapshot := PreferencesSnapshot{exists: true, err: err}
	if errors.Is(err, ErrCorruptPreferences) {
		snapshot.raw = readPreferenceBytes(root, name)
	}
	return snapshot
}

// readPreferenceBytes is the private file's bytes, or nil when they cannot
// be read safely.
func readPreferenceBytes(root *os.Root, name string) []byte {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) || info.Size() > maxPreferencesBytes {
		return nil
	}
	data, err := root.ReadFile(name)
	if err != nil || len(data) > maxPreferencesBytes {
		return nil
	}
	return data
}

// PrepareRestore removes a stored file the snapshot found corrupt, so a
// restore can write over it; Save never replaces a corrupt file. The file
// is removed only while it still holds the bytes the snapshot read.
func (store PreferencesStore) PrepareRestore(snapshot PreferencesSnapshot) error {
	if snapshot.raw == nil {
		return nil
	}
	root, name, err := store.openRoot(false, nil)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if current := readPreferenceBytes(root, name); !bytes.Equal(current, snapshot.raw) {
		return ErrCorruptPreferences
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// RestoreSnapshot finishes putting the file back after the preferences were
// saved again: it removes a file the snapshot found absent and writes back
// the bytes of a file that could not be read as preferences.
func (store PreferencesStore) RestoreSnapshot(snapshot PreferencesSnapshot) error {
	if snapshot.exists && snapshot.err == nil {
		return nil
	}
	if snapshot.exists && snapshot.raw == nil {
		// Bytes that could not be read could not be replaced either.
		return nil
	}
	root, name, err := store.openRoot(snapshot.exists, nil)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if !snapshot.exists {
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writePreferenceBytes(root, name, snapshot.raw)
}

// writePreferenceBytes replaces the file with data through a private
// temporary file.
func writePreferenceBytes(root *os.Root, name string, data []byte) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temporary := ".preferences-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := root.Rename(temporary, name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	return syncRecoveryDirectory(root)
}

// maxShortcutStyleName bounds a style name a newer version may write.
const maxShortcutStyleName = 128

// validShortcutStyleName keeps any style name a newer version may use and
// rejects only what cannot be a name: overlong text and control characters.
func validShortcutStyleName(name string) bool {
	if len(name) > maxShortcutStyleName || !utf8.ValidString(name) {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}
