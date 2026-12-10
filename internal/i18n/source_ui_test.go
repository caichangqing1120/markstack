package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uiLiteral struct{ position, text string }

// Follow text-producing operations only. Walking a width expression such as
// len(menuItems) would turn an already translated menu table into a false hit.
func textChildren(expression ast.Expr) []ast.Expr {
	switch value := expression.(type) {
	case *ast.ParenExpr:
		return []ast.Expr{value.X}
	case *ast.BinaryExpr:
		if value.Op == token.ADD {
			return []ast.Expr{value.X, value.Y}
		}
	case *ast.CallExpr:
		switch sourceCallName(value) {
		case "Sprintf", "Sprint", "Join":
			return value.Args
		case "ellipsize", "ellipsizeWeight", "ellipsizeStyle":
			if len(value.Args) > 1 {
				return value.Args[1:2]
			}
		case "TrimSpace", "TrimPrefix", "TrimSuffix", "ToUpper", "ToLower":
			if len(value.Args) > 0 {
				return value.Args[:1]
			}
		}
	}
	return nil
}

func sourceCallName(call *ast.CallExpr) string {
	switch function := call.Fun.(type) {
	case *ast.Ident:
		return function.Name
	case *ast.SelectorExpr:
		return function.Sel.Name
	}
	return ""
}

func rawUIStrings(expression ast.Expr, seen map[*ast.Object]bool) []string {
	if expression == nil {
		return nil
	}
	switch value := expression.(type) {
	case *ast.Ident:
		if value.Obj != nil && !seen[value.Obj] {
			seen[value.Obj] = true
			return rawUIStrings(sourceInitializer(value), seen)
		}
	case *ast.BasicLit:
		if text, ok := sourceLiteral(value); ok && hasHan(text) {
			return []string{text}
		}
	}
	var result []string
	for _, child := range textChildren(expression) {
		result = append(result, rawUIStrings(child, seen)...)
	}
	return result
}

func rawUIInFiles(t *testing.T, files []string) []uiLiteral {
	t.Helper()
	positions := token.NewFileSet()
	var result []uiLiteral
	fields := map[string]bool{"message": true, "feedback": true, "label": true, "hint": true, "placeholder": true, "title": true, "caption": true, "tooltip": true, "description": true, "errortext": true}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		bilingual := make(map[*ast.KeyValueExpr]bool)
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.CompositeLit); ok {
				entries := make(map[string]*ast.KeyValueExpr)
				for _, element := range literal.Elts {
					if field, ok := element.(*ast.KeyValueExpr); ok {
						if key, ok := field.Key.(*ast.Ident); ok {
							entries[strings.ToLower(key.Name)] = field
						}
					}
				}
				if entries["en"] != nil {
					for _, name := range []string{"zh", "label"} {
						if field := entries[name]; field != nil {
							bilingual[field] = true
						}
					}
				}
			}
			return true
		})
		seen := make(map[string]bool)
		used := make(map[*ast.Object]bool)
		var roots []ast.Expr
		add := func(expression ast.Expr) {
			roots = append(roots, expression)
			for _, text := range rawUIStrings(expression, make(map[*ast.Object]bool)) {
				position := positions.Position(expression.Pos()).String()
				key := position + text
				if !seen[key] {
					seen[key] = true
					result = append(result, uiLiteral{position, text})
				}
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.AssignStmt:
				if len(value.Lhs) == len(value.Rhs) {
					for index, target := range value.Lhs {
						if selector, ok := target.(*ast.SelectorExpr); ok && fields[strings.ToLower(selector.Sel.Name)] {
							add(value.Rhs[index])
						}
					}
				}
			case *ast.KeyValueExpr:
				if name, ok := value.Key.(*ast.Ident); ok && !bilingual[value] && fields[strings.ToLower(name.Name)] {
					add(value.Value)
				}
			case *ast.CallExpr:
				var arguments []int
				switch sourceCallName(value) {
				case "Label", "LabelCenter", "LabelAligned", "label", "center":
					arguments = []int{0}
				case "HitWithOptions", "PresentationalText":
					arguments = []int{2}
				case "paintModalSurface":
					arguments = []int{4}
				case "iconButton":
					arguments = []int{3, 4}
				case "paintStyledButton", "labeledButton", "findCommand":
					arguments = []int{2, 3}
				case "button":
					arguments = []int{2}
					if _, method := value.Fun.(*ast.SelectorExpr); method {
						arguments = []int{1}
					}
				case "buttonVariant", "buttonNamed", "group", "groupSized":
					arguments = []int{1}
				case "row", "paintSearchInput":
					arguments = []int{2}
				case "rowAt":
					arguments = []int{4, 5}
				case "showToast":
					if len(value.Args) == 2 {
						first, firstOK := sourceLiteral(value.Args[0])
						second, secondOK := sourceLiteral(value.Args[1])
						if firstOK && secondOK && first != second && !hasHan(second) {
							break // Existing bilingual provider; catalog coverage checks it.
						}
						arguments = []int{0, 1}
					}
				}
				for _, index := range arguments {
					if index < len(value.Args) {
						add(value.Args[index])
					}
				}
			}
			return true
		})
		var mark func(ast.Expr)
		mark = func(expression ast.Expr) {
			if identifier, ok := expression.(*ast.Ident); ok {
				if identifier.Obj != nil && !used[identifier.Obj] {
					used[identifier.Obj] = true
					mark(sourceInitializer(identifier))
				}
				return
			}
			for _, child := range textChildren(expression) {
				mark(child)
			}
		}
		for _, root := range roots {
			mark(root)
		}
		// Include assignments after the initializer, such as source-kind labels
		// chosen in a switch before entering an InputSnapshot.
		for previous := -1; previous != len(used); {
			previous = len(used)
			ast.Inspect(file, func(node ast.Node) bool {
				if assignment, ok := node.(*ast.AssignStmt); ok && len(assignment.Lhs) == len(assignment.Rhs) {
					for index, target := range assignment.Lhs {
						if name, ok := target.(*ast.Ident); ok && used[name.Obj] {
							add(assignment.Rhs[index])
							mark(assignment.Rhs[index])
						}
					}
				}
				return true
			})
		}
	}
	return result
}

func TestVisibleUISourceHasNoUntranslatedChinese(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "cmd", "markstack", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range rawUIInFiles(t, files) {
		switch message.text {
		case "墨栈 MarkStack", " — 墨栈 MarkStack", "墨栈 Aa 0123 · 中文 English 日本語 한국어":
			continue // Product branding and the intentionally multilingual font sample.
		}
		t.Errorf("%s: visible UI text bypasses localization: %q", message.position, message.text)
	}
}

func TestVisibleUISourceScanFollowsTextAliasesAndSkipsLayoutMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.go")
	fixture := `package fixture
func paint(state model, canvas Canvas, name string, kind int) {
    actions := []entry{{zh: "表格", en: "Table"}}
    title := state.local("菜单", "Menu")
    canvas.Label(ellipsize(canvas, title, float32(len(actions))*20, 12), bounds, style)
    label := "Markdown 编辑器"
    if kind == 1 { label = "HTML 编辑器" }
    input := InputSnapshot{Label: label}
    canvas.Label(fmt.Sprintf("打开 %s", name), bounds, style)
    state.message = "失败：" + err.Error()
    state.message = fmt.Sprintf(state.local("打开 %s", "Open %s"), name)
    sourceExample := "# 示例文档"
}`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	messages := rawUIInFiles(t, []string{path})
	seen := make(map[string]bool)
	for _, message := range messages {
		seen[message.text] = true
	}
	if len(seen) != 4 || !seen["Markdown 编辑器"] || !seen["HTML 编辑器"] || !seen["打开 %s"] || !seen["失败："] {
		t.Fatal(fmt.Sprintf("visible text scan lost a real sink or followed metadata: %+v", messages))
	}
}
