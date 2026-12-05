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
	TemplatesRelDir       = ".markstack/templates"
	DailyNotesDir         = "daily"
	maxWorkspaceTemplates = 64
	maxTemplateFileBytes  = 256 << 10
)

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

func DefaultDailyNoteMarkdown(now time.Time, zh bool) string {
	if now.IsZero() {
		now = time.Now()
	}
	dateStr := now.Format("2006-01-02")
	weekday := WeekdayLabel(now, zh)
	if zh {
		return fmt.Sprintf("---\ntitle: %s 日记\ntags: [daily]\n---\n\n# %s · %s\n\n## 今日重点\n\n- [ ] \n\n## 随手记录\n\n\n## 复盘与沉淀\n\n", dateStr, dateStr, weekday)
	}
	return fmt.Sprintf("---\ntitle: %s Daily Note\ntags: [daily]\n---\n\n# %s · %s\n\n## Focus\n\n- [ ] \n\n## Notes\n\n\n## Reflection\n\n", dateStr, dateStr, weekday)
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
		f, openErr := dirRoot.Open(entry.Name())
		if openErr != nil {
			continue
		}
		st, statErr := f.Stat()
		if statErr != nil || !st.Mode().IsRegular() || st.Size() > maxTemplateFileBytes {
			_ = f.Close()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxTemplateFileBytes+1))
		_ = f.Close()
		if readErr != nil || len(data) > maxTemplateFileBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		body := string(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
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
	document.Editor = text.NewEditor(body)
	document.initViewHistory()
	document.Editor.MoveTo(document.Editor.RuneCount(), false)
	return document, nil
}
