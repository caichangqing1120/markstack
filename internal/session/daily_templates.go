package session

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

const (
	TemplatesRelDir           = ".markstack/templates"
	WorkspaceDailyTemplateRel = ".markstack/templates/daily.md"
	GlobalDailyTemplateName   = "daily-template.md"
	DailyNotesDir             = "daily"
	maxWorkspaceTemplates     = 64
	maxTemplateFileBytes      = 256 << 10
)

const DailyTemplateVariablesHint = "{{date}}  {{weekday}}  {{time}}  {{datetime}}  {{year}}  {{month}}  {{day}}  {{title}}"

type TemplateVars struct {
	Title string
	Now   time.Time
	ZH    bool
}

type WorkspaceTemplate struct {
	Name     string
	Filename string
	Body     string
}

var zhWeekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func WeekdayLabel(now time.Time, zh bool) string {
	if zh {
		return zhWeekdays[now.Weekday()]
	}
	return now.Weekday().String()
}

func ExpandTemplateVariables(raw string, vars TemplateVars) string {
	now := vars.Now
	if now.IsZero() {
		now = time.Now()
	}
	title := vars.Title
	if title == "" {
		if vars.ZH {
			title = "未命名笔记"
		} else {
			title = "Untitled"
		}
	}
	replacer := strings.NewReplacer(
		"{{date}}", now.Format("2006-01-02"),
		"{{time}}", now.Format("15:04"),
		"{{datetime}}", now.Format("2006-01-02 15:04"),
		"{{year}}", now.Format("2006"),
		"{{month}}", now.Format("01"),
		"{{day}}", now.Format("02"),
		"{{weekday}}", WeekdayLabel(now, vars.ZH),
		"{{title}}", title,
	)
	return replacer.Replace(raw)
}

func DailyNoteRelativePath(now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	return filepath.Join(DailyNotesDir, now.Format("2006-01-02")+".md")
}

// DefaultDailyNoteTemplate returns the unexpanded built-in daily note template
// containing {{date}} / {{weekday}} placeholders for user customization.
func DefaultDailyNoteTemplate(zh bool) string {
	if zh {
		return "---\ntitle: {{date}} 日记\ntags: [daily]\n---\n\n# {{date}} · {{weekday}}\n\n## 今日重点\n\n- [ ] \n\n## 随手记录\n\n\n## 复盘与沉淀\n\n"
	}
	return "---\ntitle: {{date}} Daily Note\ntags: [daily]\n---\n\n# {{date}} · {{weekday}}\n\n## Focus\n\n- [ ] \n\n## Notes\n\n\n## Reflection\n\n"
}

func DefaultDailyNoteMarkdown(now time.Time, zh bool) string {
	if now.IsZero() {
		now = time.Now()
	}
	return ExpandTemplateVariables(DefaultDailyNoteTemplate(zh), TemplateVars{
		Title: now.Format("2006-01-02"),
		Now:   now,
		ZH:    zh,
	})
}

func readSafeTemplateFromRoot(dirRoot *os.Root, name string) (string, bool, error) {
	info, err := dirRoot.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxTemplateFileBytes {
		return "", false, errors.New("template file is not a valid regular file")
	}
	f, err := dirRoot.Open(name)
	if err != nil {
		return "", false, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxTemplateFileBytes+1))
	_ = f.Close()
	if readErr != nil {
		return "", false, readErr
	}
	if len(data) > maxTemplateFileBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false, errors.New("template file must be valid UTF-8 text")
	}
	return string(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))), true, nil
}

// LoadDailyTemplateFile reads a standalone custom daily note template file
// without following symlinks.
func LoadDailyTemplateFile(dir, filename string) (string, bool, error) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(filename) == "" {
		return "", false, nil
	}
	info, err := os.Lstat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	if !info.IsDir() {
		return "", false, errors.New("template directory is not a directory")
	}
	dirRoot, err := os.OpenRoot(dir)
	if err != nil {
		return "", false, err
	}
	defer dirRoot.Close()
	return readSafeTemplateFromRoot(dirRoot, filename)
}

func ensureTemplateInRoot(dirRoot *os.Root, dirPath, filename, seed string, perm os.FileMode) (string, bool, error) {
	fullPath := filepath.Join(dirPath, filename)
	if info, err := dirRoot.Lstat(filename); err == nil {
		if !info.Mode().IsRegular() {
			return "", false, errors.New("template target is not a regular file")
		}
		return fullPath, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false, err
	}
	f, err := dirRoot.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fullPath, false, nil
		}
		return "", false, err
	}
	_, writeErr := f.WriteString(seed)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = dirRoot.Remove(filename)
		if writeErr != nil {
			return "", false, writeErr
		}
		if syncErr != nil {
			return "", false, syncErr
		}
		return "", false, closeErr
	}
	return fullPath, true, nil
}

// EnsureDailyTemplateFile opens or seeds a global custom daily note template in dir.
func EnsureDailyTemplateFile(dir, filename, seed string) (string, bool, error) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(filename) == "" {
		return "", false, errors.New("template directory unavailable")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", false, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", false, err
	}
	if !info.IsDir() {
		return "", false, errors.New("template directory is not a directory")
	}
	dirRoot, err := os.OpenRoot(dir)
	if err != nil {
		return "", false, err
	}
	defer dirRoot.Close()
	return ensureTemplateInRoot(dirRoot, dir, filename, seed, 0600)
}

// EnsureWorkspaceDailyTemplate opens or seeds <root>/.markstack/templates/daily.md
// without following symlinks inside the workspace.
func EnsureWorkspaceDailyTemplate(root, seed string) (string, bool, error) {
	if strings.TrimSpace(root) == "" {
		return "", false, errors.New("no active workspace")
	}
	wsRoot, err := os.OpenRoot(root)
	if err != nil {
		return "", false, err
	}
	defer wsRoot.Close()
	for _, relDir := range []string{".markstack", filepath.FromSlash(TemplatesRelDir)} {
		info, statErr := wsRoot.Lstat(relDir)
		if errors.Is(statErr, os.ErrNotExist) {
			if mkErr := wsRoot.Mkdir(relDir, 0755); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
				return "", false, mkErr
			}
			info, statErr = wsRoot.Lstat(relDir)
		}
		if statErr != nil {
			return "", false, statErr
		}
		if !info.IsDir() {
			return "", false, errors.New("workspace template directory is not a directory")
		}
	}
	tplRoot, err := wsRoot.OpenRoot(filepath.FromSlash(TemplatesRelDir))
	if err != nil {
		return "", false, err
	}
	defer tplRoot.Close()
	tplDir := filepath.Join(root, filepath.FromSlash(TemplatesRelDir))
	return ensureTemplateInRoot(tplRoot, tplDir, "daily.md", seed, 0644)
}

// RemoveDailyTemplateFile deletes a regular custom daily template file without following symlinks.
func RemoveDailyTemplateFile(dir, filename string) (bool, error) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(filename) == "" {
		return false, nil
	}
	dirRoot, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer dirRoot.Close()
	info, err := dirRoot.Lstat(filename)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("template target is not a regular file")
	}
	if err := dirRoot.Remove(filename); err != nil {
		return false, err
	}
	return true, nil
}

// LoadWorkspaceTemplates reads custom Markdown templates under <root>/.markstack/templates/*.md.
func LoadWorkspaceTemplates(root string) ([]WorkspaceTemplate, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	tplDir := filepath.Join(root, filepath.FromSlash(TemplatesRelDir))
	info, err := os.Lstat(tplDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}
	dirRoot, err := os.OpenRoot(tplDir)
	if err != nil {
		return nil, err
	}
	defer dirRoot.Close()

	entries, err := os.ReadDir(tplDir)
	if err != nil {
		return nil, err
	}
	var out []WorkspaceTemplate
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			continue
		}
		if len(out) >= maxWorkspaceTemplates {
			break
		}
		body, ok, readErr := readSafeTemplateFromRoot(dirRoot, entry.Name())
		if readErr != nil || !ok {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		out = append(out, WorkspaceTemplate{
			Name:     stem,
			Filename: entry.Name(),
			Body:     body,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (session *Session) NewFromExpandedTemplate(titleStem, body string) (*Document, error) {
	if session.pending != nil {
		return nil, errors.New("another document transition is pending")
	}
	document := session.NewDocument()
	if titleStem == "" {
		titleStem = "笔记"
	}
	document.Title = fmt.Sprintf("%s-%d.md", titleStem, document.ID)
	document.Editor = text.NewEditor(normalizedNewlines(body, document.Newline()))
	document.initViewHistory()
	document.Editor.MoveTo(document.Editor.RuneCount(), false)
	return document, nil
}
