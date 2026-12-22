package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

type sourceMessage struct {
	zh, english, position string
}

type argumentPair struct{ first, second int }

func bilingualFields(fields *ast.FieldList) []argumentPair {
	if fields == nil {
		return nil
	}
	positions := make(map[string]int)
	index := 0
	for _, field := range fields.List {
		for _, name := range field.Names {
			positions[strings.ToLower(name.Name)] = index
			index++
		}
		if len(field.Names) == 0 {
			index++
		}
	}
	var pairs []argumentPair
	for name, first := range positions {
		if strings.Contains(name, "zh") {
			secondName := strings.Replace(name, "zh", "en", 1)
			if name == "zh" {
				if _, exists := positions[secondName]; !exists {
					secondName = "english"
				}
			}
			if second, ok := positions[secondName]; ok {
				pairs = append(pairs, argumentPair{first, second})
			}
		}
	}
	// Slash command metadata uses label/en instead of zh/en. It still reaches
	// the same local(label, en) boundary and needs stable catalog coverage.
	if first, ok := positions["label"]; ok {
		if second, ok := positions["en"]; ok {
			pairs = append(pairs, argumentPair{first, second})
		}
	}
	return pairs
}

// This scans the actual application directory, including newly added files.
// Bilingual struct rows and helper arguments feed the same Legacy index as
// direct local calls. Runtime filenames and error causes are not message keys.
func applicationMessages(t *testing.T) ([]sourceMessage, []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "cmd", "markstack", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	// Domain-owned settings, findings and errors share the window catalog.
	for _, domain := range []string{"keybindings", "publication", "session", "markdownedit/command", "editproposal", "markdownmedia", "aiclient", "themepack", "workspace", "updatecoord", "secrets", "imagehost"} {
		provider, err := filepath.Glob(filepath.Join("..", domain, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, provider...)
	}
	return messagesInFiles(t, files)
}

func messagesInFiles(t *testing.T, files []string) ([]sourceMessage, []string) {
	t.Helper()
	positions := token.NewFileSet()
	var parsed []*ast.File
	helperArguments := make(map[string][]argumentPair)
	registerHelper := func(name string, pairs []argumentPair) {
		for _, pair := range pairs {
			if !slices.Contains(helperArguments[name], pair) {
				helperArguments[name] = append(helperArguments[name], pair)
			}
		}
	}
	structArguments := make(map[string][]argumentPair)
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		ast.Inspect(file, func(node ast.Node) bool {
			if assignment, ok := node.(*ast.AssignStmt); ok && len(assignment.Lhs) == len(assignment.Rhs) {
				for index, expression := range assignment.Rhs {
					if function, ok := expression.(*ast.FuncLit); ok {
						if name, ok := assignment.Lhs[index].(*ast.Ident); ok {
							registerHelper(name.Name, bilingualFields(function.Type.Params))
						}
					}
				}
			}
			if declaration, ok := node.(*ast.ValueSpec); ok && len(declaration.Names) == len(declaration.Values) {
				for index, expression := range declaration.Values {
					if function, ok := expression.(*ast.FuncLit); ok {
						registerHelper(declaration.Names[index].Name, bilingualFields(function.Type.Params))
					}
				}
			}
			if declaration, ok := node.(*ast.TypeSpec); ok {
				if fields, ok := declaration.Type.(*ast.StructType); ok {
					structArguments[file.Name.Name+"."+declaration.Name.Name] = bilingualFields(fields.Fields)
				}
			}
			return true
		})
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			registerHelper(function.Name.Name, bilingualFields(function.Type.Params))
		}
	}
	inferredTypes := make(map[*ast.CompositeLit]ast.Expr)
	var messages []sourceMessage
	var dynamic []string
	addPair := func(first, second ast.Expr, direct bool) {
		zh, firstOK := sourceLiteral(first)
		english, secondOK := sourceLiteral(second)
		if !firstOK || !secondOK {
			return
		}
		if zh == "" && english == "" {
			return // Optional palette labels use empty strings to inherit the menu label.
		}
		if !direct && (!hasHan(zh) || hasHan(english)) {
			return
		}
		messages = append(messages, sourceMessage{zh, english, positions.Position(first.Pos()).String()})
	}
	for _, file := range parsed {
		ast.Inspect(file, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.FuncDecl:
				if pairs := bilingualFields(value.Type.Results); len(pairs) != 0 && value.Body != nil {
					ast.Inspect(value.Body, func(child ast.Node) bool {
						if returned, ok := child.(*ast.ReturnStmt); ok {
							for _, pair := range pairs {
								if pair.first < len(returned.Results) && pair.second < len(returned.Results) {
									addPair(returned.Results[pair.first], returned.Results[pair.second], true)
								}
							}
						}
						return true
					})
				}
			case *ast.CallExpr:
				name := ""
				switch function := value.Fun.(type) {
				case *ast.Ident:
					name = function.Name
				case *ast.SelectorExpr:
					name = function.Sel.Name
				}
				if name == "Legacy" && len(value.Args) == 3 {
					addPair(value.Args[1], value.Args[2], true)
				} else if name == "local" && len(value.Args) == 2 {
					addPair(value.Args[0], value.Args[1], true)
					for _, argument := range value.Args {
						if _, ok := sourceLiteral(argument); !ok && buildsSentence(argument) {
							dynamic = append(dynamic, positions.Position(value.Pos()).String())
							break
						}
					}
				} else {
					for _, arguments := range helperArguments[name] {
						if arguments.first < len(value.Args) && arguments.second < len(value.Args) {
							addPair(value.Args[arguments.first], value.Args[arguments.second], true)
						}
					}
				}
			case *ast.CompositeLit:
				literalType := value.Type
				if literalType == nil {
					literalType = inferredTypes[value]
				}
				var pairs []argumentPair
				direct := true
				switch kind := literalType.(type) {
				case *ast.Ident:
					pairs = structArguments[file.Name.Name+"."+kind.Name]
				case *ast.StructType:
					pairs = bilingualFields(kind.Fields)
				case *ast.ArrayType:
					for _, element := range value.Elts {
						if row, ok := element.(*ast.CompositeLit); ok {
							inferredTypes[row] = kind.Elt
						}
					}
					if length, ok := kind.Len.(*ast.BasicLit); ok && length.Value == "2" {
						if element, ok := kind.Elt.(*ast.Ident); ok && element.Name == "string" {
							pairs, direct = []argumentPair{{0, 1}}, false
						}
					}
				}
				fields := make(map[string]ast.Expr)
				keyed := false
				for _, element := range value.Elts {
					if field, ok := element.(*ast.KeyValueExpr); ok {
						keyed = true
						if key, ok := field.Key.(*ast.Ident); ok {
							fields[strings.ToLower(key.Name)] = field.Value
						}
					}
				}
				if !keyed {
					for _, arguments := range pairs {
						if arguments.first < len(value.Elts) && arguments.second < len(value.Elts) {
							addPair(value.Elts[arguments.first], value.Elts[arguments.second], direct)
						}
					}
				}
				for name, first := range fields {
					if strings.Contains(name, "zh") {
						if second := fields[strings.Replace(name, "zh", "en", 1)]; second != nil {
							addPair(first, second, true)
						}
					}
				}
				if first, ok := fields["label"]; ok {
					if second, ok := fields["en"]; ok {
						addPair(first, second, true)
					}
				}
			}
			return true
		})
	}
	return messages, dynamic
}

func TestCatalogASTCoversApplicationMessages(t *testing.T) {
	messages, _ := applicationMessages(t)
	seen := make(map[legacyPair]bool)
	var missing []string
	for _, message := range messages {
		pair := legacyPair{message.zh, message.english}
		if seen[pair] {
			continue
		}
		seen[pair] = true
		if _, ok := LegacyKey(message.zh, message.english); !ok {
			missing = append(missing, fmt.Sprintf("%s: %q / %q", message.position, message.zh, message.english))
		}
	}
	if len(seen) < 1000 {
		t.Fatalf("source scan unexpectedly found only %d bilingual messages", len(seen))
	}
	if len(missing) != 0 {
		t.Fatalf("%d application messages have no stable catalog key (first %d):\n%s", len(missing), min(len(missing), 12), strings.Join(missing[:min(len(missing), 12)], "\n"))
	}
}

func TestDynamicSentencesTranslateBeforeFormatting(t *testing.T) {
	_, dynamic := applicationMessages(t)
	if len(dynamic) != 0 {
		t.Fatalf("translate templates before formatting or concatenating runtime values:\n%s", strings.Join(dynamic, "\n"))
	}
}

func TestStableCatalogKeysAtCallSitesExist(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "cmd", "markstack", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	englishCatalog := defaultStore.catalog(English)
	positions := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		alias := ""
		for _, dependency := range file.Imports {
			if dependency.Path.Value == `"markstack/internal/i18n"` {
				alias = "i18n"
				if dependency.Name != nil {
					alias = dependency.Name.Name
				}
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			function, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || function.Sel.Name != "Text" {
				return true
			}
			qualifier, ok := function.X.(*ast.Ident)
			if !ok || qualifier.Name != alias {
				return true
			}
			if key, literal := sourceLiteral(call.Args[1]); literal {
				if _, exists := englishCatalog[key]; !exists {
					t.Errorf("%s: unknown stable message key %q", positions.Position(call.Pos()), key)
				}
			}
			return true
		})
	}
}

func TestSourceScanSeparatesBilingualRowsFromSettingValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.go")
	fixture := `package fixture
type commandSpec struct { id int; zh, en string }
type slashSpec struct { id, label, en string }
type settingOption struct { value, label, description string }
var commands = []commandSpec{{0, "删除表格", "Delete Table"}}
var slash = []slashSpec{{id: "table", label: "表格", en: "Table"}}
var options = []settingOption{{"zh-CN", "简体中文", ""}}
var fallback = commandSpec{zh: "", en: ""}
var prompts = [][2]string{{"提示", "Hint"}}
func toast(zh, english string) {}
func errorLabel() (zh, en string) { return "命令失败", "Command failed" }
func show(local func(string,string)string) {
	toastRow := func(kind int, zh, en string) {}
	toastRow(0, "丢弃全部", "Discard all")
    local("取消", "Cancel")
    toast("完成", "Done")
    local(fmt.Sprintf("%d字", 1), fmt.Sprintf("%d words", 1))
}`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	messages, dynamic := messagesInFiles(t, []string{path})
	if len(messages) != 7 || len(dynamic) != 1 {
		t.Fatalf("real bilingual messages=%v dynamic=%v; want 7 messages and one constructed sentence", messages, dynamic)
	}
	for _, message := range messages {
		if message.english == "" || message.english == "0" {
			t.Fatalf("a setting value or inherited label became a message: %+v", message)
		}
	}
}

func TestSourceScanFollowsBilingualSentenceAliases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.go")
	fixture := `package fixture
func show(local func(string,string)string, name string) {
    zh := fmt.Sprintf("已安装命令：%s", name)
    en := fmt.Sprintf("Installed command: %s", name)
    local(zh, en)
    var capturedZH = "已记入笔记 · " + name
    var capturedEN = "Captured to note · " + name
    local(capturedZH, capturedEN)
    const cancelZH, cancelEN = "取消", "Cancel"
    local(cancelZH, cancelEN)
    message := fmt.Sprintf(local("命令：%s", "Command: %s"), name)
    local(message, message)
    failure := local("命令失败：", "Command failed: ") + name
    local(failure, failure)
}`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	messages, dynamic := messagesInFiles(t, []string{path})
	if len(messages) != 3 || len(dynamic) != 2 {
		t.Fatalf("messages=%v dynamic=%v; want three static templates and two preformatted bilingual aliases", messages, dynamic)
	}
}

func sourceLiteral(expression ast.Expr) (string, bool) {
	switch value := expression.(type) {
	case *ast.Ident:
		if initializer := sourceInitializer(value); initializer != nil {
			return sourceLiteral(initializer)
		}
	case *ast.BasicLit:
		if value.Kind == token.STRING {
			text, err := strconv.Unquote(value.Value)
			return text, err == nil
		}
	case *ast.ParenExpr:
		return sourceLiteral(value.X)
	case *ast.BinaryExpr:
		if value.Op == token.ADD {
			first, firstOK := sourceLiteral(value.X)
			second, secondOK := sourceLiteral(value.Y)
			return first + second, firstOK && secondOK
		}
	}
	return "", false
}

func buildsSentence(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		if initializer := sourceInitializer(value); initializer != nil {
			return buildsSentence(initializer)
		}
	case *ast.BinaryExpr:
		return value.Op == token.ADD && !translatedSentence(value.X) && !translatedSentence(value.Y)
	case *ast.ParenExpr:
		return buildsSentence(value.X)
	case *ast.CallExpr:
		if function, ok := value.Fun.(*ast.SelectorExpr); ok {
			return function.Sel.Name == "Sprintf" && (len(value.Args) == 0 || !translatedSentence(value.Args[0]))
		}
	}
	return false
}

// Follow the declaration that the Go parser binds to this local name. Tuple
// returns and parameters are deliberately unresolved rather than guessed.
func sourceInitializer(identifier *ast.Ident) ast.Expr {
	if identifier.Obj == nil {
		return nil
	}
	switch declaration := identifier.Obj.Decl.(type) {
	case *ast.AssignStmt:
		if len(declaration.Lhs) == len(declaration.Rhs) {
			for index, target := range declaration.Lhs {
				if name, ok := target.(*ast.Ident); ok && name.Name == identifier.Name {
					return declaration.Rhs[index]
				}
			}
		}
	case *ast.ValueSpec:
		if len(declaration.Names) == len(declaration.Values) {
			for index, name := range declaration.Names {
				if name.Name == identifier.Name {
					return declaration.Values[index]
				}
			}
		}
	}
	return nil
}

func translatedSentence(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		if initializer := sourceInitializer(value); initializer != nil {
			return translatedSentence(initializer)
		}
	case *ast.ParenExpr:
		return translatedSentence(value.X)
	case *ast.BinaryExpr:
		return value.Op == token.ADD && (translatedSentence(value.X) || translatedSentence(value.Y))
	case *ast.CallExpr:
		if function, ok := value.Fun.(*ast.Ident); ok {
			return function.Name == "local"
		}
		if function, ok := value.Fun.(*ast.SelectorExpr); ok {
			return function.Sel.Name == "local" || function.Sel.Name == "Text" ||
				(function.Sel.Name == "Sprintf" && len(value.Args) != 0 && translatedSentence(value.Args[0]))
		}
	}
	return false
}

func hasHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}
