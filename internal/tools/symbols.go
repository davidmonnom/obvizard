package tools

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	maxDefinitions = 40
	maxReferences  = 100
	// maxTestMatches bounds the lines read to find the tests of a file or
	// symbol, and maxTestFiles the files listed.
	maxTestMatches = 400
	maxTestFiles   = 40
)

// symbolName is an identifier of the languages checks read, "$" included
// for JavaScript.
var symbolName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// The tools below find symbols by name, with patterns for the usual ways
// languages declare them. They read text, not a syntax tree: a symbol with
// the same name in another class or module is found too, which each
// description says.

// symbolArgument reads the symbol argument: an identifier, or the last part
// of a dotted name such as SaleOrder.action_confirm.
func symbolArgument(args Arguments) (string, error) {
	symbol := args.String("symbol")
	if i := strings.LastIndexByte(symbol, '.'); i >= 0 {
		symbol = symbol[i+1:]
	}
	if !symbolName.MatchString(symbol) {
		return "", errors.New("Give the name of a function, method, class, type or variable, such as action_confirm.")
	}
	return symbol, nil
}

// word matches a symbol not inside a longer identifier. It is written for
// POSIX extended regular expressions, which Git reads, and for Go's.
func word(symbol string) string {
	return `(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(symbol) + `($|[^A-Za-z0-9_$])`
}

// definitionPattern matches the lines that declare a symbol: after a keyword
// (def, class, function, func, type, const and the like), as a method of a
// Go type or of a JavaScript class or object, or assigned at the start of a
// line.
func definitionPattern(symbol string) string {
	s := regexp.QuoteMeta(symbol)
	end := `($|[^A-Za-z0-9_$])`
	space := `[[:space:]]`
	return strings.Join([]string{
		`(^|[^A-Za-z0-9_$])(def|class|function\*?|func|fn|fun|interface|type|enum|struct|trait|module|const|let|var)` + space + `+` + s + end,
		`^func` + space + `*\([^)]*\)` + space + `*` + s + space + `*[(\[]`,
		`^` + space + `*((static|async|get|set|public|private|protected)` + space + `+)*` + s + space + `*\([^)]*\)` + space + `*\{`,
		`(^|[^A-Za-z0-9_$.])` + s + space + `*[:=]` + space + `*(async` + space + `+)?(function|\([^)]*\)` + space + `*=>)`,
		`^` + s + space + `*=[^=]`,
	}, "|")
}

var symbolParameters = []Parameter{
	{Name: "symbol", Type: "string", Description: "Name of a function, method, class, type or variable.", Required: true},
	{Name: "paths", Type: "array", Description: "Folders, files or patterns to search in, such as addons/sale or *.py."},
}

var definitionTool = Tool{
	Name: "definition",
	Description: "Finds where a function, method, class, type or variable is declared, at the head of the pull request, " +
		"in Python, JavaScript, TypeScript, Go and languages that declare the same way. By name only: every declaration " +
		"of that name is listed, whatever its class or module. Use paths to narrow.",
	Parameters: symbolParameters,
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		symbol, err := symbolArgument(args)
		if err != nil {
			return "", err
		}
		matches, more, err := w.Search(ctx, s, definitionPattern(symbol), false, args.Strings("paths"), maxDefinitions)
		if err != nil {
			return "", err
		}
		if len(matches) == 0 {
			return "No declaration of " + symbol + " found. It may be declared another way: try search.", nil
		}
		return FormatMatches(s, matches, more), nil
	},
}

var referencesTool = Tool{
	Name: "references",
	Description: "Lists the lines that use a function, method, class, type or variable, at the head of the pull request: " +
		"callers, imports, overrides that call it. Its declarations are left out. By name only: uses of another symbol " +
		"with the same name are listed too. Use paths to narrow. Returns at most 100 lines.",
	Parameters: symbolParameters,
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		symbol, err := symbolArgument(args)
		if err != nil {
			return "", err
		}
		// Declarations are filtered out afterwards: room for them is asked too.
		found, more, err := w.Search(ctx, s, word(symbol), false, args.Strings("paths"), maxReferences+maxDefinitions)
		if err != nil {
			return "", err
		}
		declares := regexp.MustCompile(definitionPattern(symbol))
		var uses []Match
		for _, m := range found {
			if declares.MatchString(m.Text) {
				continue
			}
			if len(uses) == maxReferences {
				more = true
				break
			}
			uses = append(uses, m)
		}
		if len(uses) == 0 {
			return "No use of " + symbol + " found besides its declarations.", nil
		}
		return FormatMatches(s, uses, more), nil
	},
}

// testPaths are where tests live, by the conventions of the languages checks
// read: test folders, and file names that say so.
var testPaths = []string{
	"tests/*", "*/tests/*", "test/*", "*/test/*", "*/__tests__/*", "__tests__/*",
	"*test_*.py", "*_test.py", "*_test.go", "*.test.*", "*.spec.*", "*_spec.rb", "*Test.java", "*Tests.cs",
}

var relatedTestsTool = Tool{
	Name: "related_tests",
	Description: "Lists the test files that mention a file or a symbol, at the head of the pull request, and says which of " +
		"them the pull request changes. Use it to see whether a change is tested before saying nothing tests it. A file " +
		"is looked for by its name without extension, as imports and module paths write it. By name only: check what " +
		"each test does before relying on it.",
	Parameters: []Parameter{
		{Name: "path", Type: "string", Description: "File whose tests to find, relative to the repository."},
		{Name: "symbol", Type: "string", Description: "Function, method or class whose tests to find."},
	},
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		var terms []string
		if args.String("path") != "" {
			file, err := cleanPath(args.String("path"))
			if err != nil {
				return "", err
			}
			base := path.Base(file)
			if name := strings.TrimSuffix(base, path.Ext(base)); symbolName.MatchString(name) {
				terms = append(terms, name)
			}
		}
		if args.String("symbol") != "" {
			symbol, err := symbolArgument(args)
			if err != nil {
				return "", err
			}
			terms = append(terms, symbol)
		}
		if len(terms) == 0 {
			return "", errors.New("Give a path, a symbol, or both.")
		}
		changed := map[string]bool{}
		if files, err := w.pullDiff(s); err == nil {
			for _, f := range files {
				changed[f.path] = true
			}
		}
		type testFile struct {
			path  string
			lines int
			first Match
			terms []string
		}
		byPath := map[string]*testFile{}
		cut := false
		for _, term := range terms {
			matches, more, err := w.Search(ctx, s, word(term), false, testPaths, maxTestMatches)
			if err != nil {
				return "", err
			}
			cut = cut || more
			for _, m := range matches {
				file := byPath[m.Path]
				if file == nil {
					file = &testFile{path: m.Path, first: m}
					byPath[m.Path] = file
				}
				file.lines++
				if !slices.Contains(file.terms, term) {
					file.terms = append(file.terms, term)
				}
			}
		}
		subject := strings.Join(terms, " or ")
		if len(byPath) == 0 {
			return "No test file mentions " + subject + " in " + s.Folder + ". Tests may reach it indirectly: search for what calls it.", nil
		}
		files := make([]*testFile, 0, len(byPath))
		for _, file := range byPath {
			files = append(files, file)
		}
		// Tests the pull request changes first, then those that mention it most.
		sort.Slice(files, func(i, j int) bool {
			a, b := files[i], files[j]
			if changed[a.path] != changed[b.path] {
				return changed[a.path]
			}
			if a.lines != b.lines {
				return a.lines > b.lines
			}
			return a.path < b.path
		})
		var b strings.Builder
		fmt.Fprintf(&b, "%d test files mention %s in %s:\n", len(files), subject, s.Folder)
		for i, file := range files {
			if i == maxTestFiles {
				fmt.Fprintf(&b, "and %d more\n", len(files)-i)
				break
			}
			mark := ""
			if changed[file.path] {
				mark = " [changed by the pull request]"
			}
			text := strings.TrimSpace(file.first.Text)
			if len(text) > 160 {
				text = text[:160] + "…"
			}
			fmt.Fprintf(&b, "%s/%s%s: %d lines mention %s, first at %d: %s\n", s.Folder, file.path, mark, file.lines,
				strings.Join(file.terms, " and "), file.first.Line, text)
		}
		if cut {
			b.WriteString("[More matches than read: give a symbol, or a path with a less common name.]\n")
		}
		return b.String(), nil
	},
}
