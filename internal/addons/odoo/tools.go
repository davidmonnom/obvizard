package odoo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"obvizard/internal/github"
	"obvizard/internal/tools"
)

// maxMatches bounds what each Odoo tool reports per kind of result.
const maxMatches = 60

// Tools offers the Odoo tools when a pull request is in Odoo Community or
// Enterprise. They search every code folder of the check, so the other
// repository counts too when it is read as context.
func (a Addon) Tools(pulls []github.PullRequest) []tools.Tool {
	for _, pr := range pulls {
		if isOdoo(pr) {
			return a.AllTools()
		}
	}
	return nil
}

// AllTools are the Odoo tools.
func (Addon) AllTools() []tools.Tool {
	return []tools.Tool{modelTool, xmlidTool, viewsTool, fieldTool, dependsTool, accessTool}
}

var (
	modelName = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
	xmlidName = regexp.MustCompile(`^([A-Za-z0-9_]+\.)?[A-Za-z0-9_]+$`)
	classLine = regexp.MustCompile(`^\s*class\s+([A-Za-z0-9_]+)`)
	fieldName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	// dependsList is the list of a manifest's "depends" key, and quotedName
	// each module in it.
	dependsList = regexp.MustCompile(`(?s)['"]depends['"]\s*:\s*\[(.*?)\]`)
	quotedName  = regexp.MustCompile(`['"]([A-Za-z0-9_]+)['"]`)
	recordID    = regexp.MustCompile(`<record\b[^>]*\bid=["']([^"']+)["']`)
	inheritID   = regexp.MustCompile(`name=["']inherit_id["'][^>]*\bref=["']([^"']+)["']`)
)

// ere escapes a name for a POSIX extended regular expression: names are
// checked first, so only dots need escaping.
func ere(name string) string { return strings.ReplaceAll(name, ".", `\.`) }

var modelTool = tools.Tool{
	Name: "odoo_model",
	Description: "Finds where an Odoo model is defined (_name), extended (_inherit) and delegated to (_inherits), " +
		"in every code folder of the check, with the Python class of each. Use it to follow a model across modules " +
		"and between Community and Enterprise. Declarations on one line only: search multi-line _inherit lists.",
	Parameters: []tools.Parameter{{Name: "model", Type: "string", Description: "Technical name, such as sale.order.", Required: true}},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		model := args.String("model")
		if !modelName.MatchString(model) {
			return "", fmt.Errorf("Invalid model name %q: give its technical name, such as sale.order.", model)
		}
		quoted := `['"]` + ere(model) + `['"]`
		pattern := `_(name|inherit|inherits)[[:space:]]*=.*` + quoted
		defines := regexp.MustCompile(`_name\s*=\s*['"]` + regexp.QuoteMeta(model) + `['"]`)
		delegates := regexp.MustCompile(`_inherits\s*=`)
		groups := map[string][]string{}
		for _, s := range sources(w, args) {
			matches, more, err := w.Search(ctx, s, pattern, false, []string{"*.py"}, maxMatches)
			if err != nil {
				return "", err
			}
			for _, m := range matches {
				kind := "Extended in (_inherit)"
				switch {
				case defines.MatchString(m.Text):
					kind = "Defined in (_name)"
				case delegates.MatchString(m.Text):
					kind = "Delegated to by (_inherits)"
				}
				line := fmt.Sprintf("  %s/%s:%d", s.Folder, m.Path, m.Line)
				if class := classAt(w, s, m.Path, m.Line); class != "" {
					line += " class " + class
				}
				groups[kind] = append(groups[kind], line)
			}
			if more {
				groups["More"] = append(groups["More"], "  "+s.Folder+": more matches, narrow with search")
			}
		}
		return report(model, groups, []string{"Defined in (_name)", "Extended in (_inherit)", "Delegated to by (_inherits)", "More"}), nil
	},
}

var xmlidTool = tools.Tool{
	Name: "odoo_xmlid",
	Description: "Finds where an Odoo XML ID is defined (records in XML data files, rows in CSV files) and, given as " +
		"module.name, where it is referenced (ref(), ref=\"\", %(...)d, env.ref) in Python, XML and JavaScript.",
	Parameters: []tools.Parameter{{Name: "xmlid", Type: "string", Description: "module.name, or name alone for its definitions only.", Required: true}},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		xmlid := args.String("xmlid")
		if !xmlidName.MatchString(xmlid) {
			return "", fmt.Errorf("Invalid XML ID %q: give module.name, such as sale.view_order_form.", xmlid)
		}
		module, name, qualified := strings.Cut(xmlid, ".")
		if !qualified {
			module, name = "", xmlid
		}
		groups := map[string][]string{}
		for _, s := range sources(w, args) {
			definitions := []struct{ pattern, ext string }{
				{`id=["']` + ere(name) + `["']`, "xml"},
				{`^` + ere(name) + `,`, "csv"},
			}
			for _, d := range definitions {
				matches, _, err := w.Search(ctx, s, d.pattern, false, modulePaths(module, d.ext), maxMatches)
				if err != nil {
					return "", err
				}
				for _, m := range matches {
					groups["Defined in"] = append(groups["Defined in"], fmt.Sprintf("  %s/%s:%d: %s", s.Folder, m.Path, m.Line, short(m.Text)))
				}
			}
			if !qualified {
				continue
			}
			pattern := ere(module+"."+name) + `['")]`
			matches, more, err := w.Search(ctx, s, pattern, false, []string{"*.py", "*.xml", "*.js"}, maxMatches)
			if err != nil {
				return "", err
			}
			// Within its module, XML may leave the module out.
			local, _, err := w.Search(ctx, s, `ref=["']`+ere(name)+`["']`, false, modulePaths(module, "xml"), maxMatches)
			if err != nil {
				return "", err
			}
			for _, m := range append(matches, local...) {
				groups["Referenced in"] = append(groups["Referenced in"], fmt.Sprintf("  %s/%s:%d: %s", s.Folder, m.Path, m.Line, short(m.Text)))
			}
			if more {
				groups["More"] = append(groups["More"], "  "+s.Folder+": more references, narrow with search")
			}
		}
		return report(xmlid, groups, []string{"Defined in", "Referenced in", "More"}), nil
	},
}

var viewsTool = tools.Tool{
	Name: "odoo_views",
	Description: "Lists the XML views of an Odoo model in every code folder of the check, with each view's XML ID " +
		"and the view it inherits, if any.",
	Parameters: []tools.Parameter{{Name: "model", Type: "string", Description: "Technical name, such as sale.order.", Required: true}},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		model := args.String("model")
		if !modelName.MatchString(model) {
			return "", fmt.Errorf("Invalid model name %q: give its technical name, such as sale.order.", model)
		}
		pattern := `<field name=["']model["']>` + ere(model) + `</field>`
		var lines []string
		for _, s := range sources(w, args) {
			matches, more, err := w.Search(ctx, s, pattern, false, []string{"*.xml"}, maxMatches)
			if err != nil {
				return "", err
			}
			for _, m := range matches {
				lines = append(lines, "  "+describeView(w, s, m))
			}
			if more {
				lines = append(lines, "  "+s.Folder+": more views, narrow with search")
			}
		}
		return report(model, map[string][]string{"Views": lines}, []string{"Views"}), nil
	},
}

var fieldTool = tools.Tool{
	Name: "odoo_field",
	Description: "Finds where a field of an Odoo model is declared: in the class that defines the model and in every " +
		"class that extends it, in every code folder of the check, with the first line of each declaration. Use it to " +
		"see every module that redefines a field before judging a change to it. A field inherited from a mixin or a " +
		"parent model is declared on that model: look it up there.",
	Parameters: []tools.Parameter{
		{Name: "model", Type: "string", Description: "Technical name, such as sale.order.", Required: true},
		{Name: "field", Type: "string", Description: "Field name, such as amount_total.", Required: true},
	},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		model, field := args.String("model"), args.String("field")
		if !modelName.MatchString(model) {
			return "", fmt.Errorf("Invalid model name %q: give its technical name, such as sale.order.", model)
		}
		if !fieldName.MatchString(field) {
			return "", fmt.Errorf("Invalid field name %q: give it as declared, such as amount_total.", field)
		}
		declares := `_(name|inherit)[[:space:]]*=.*['"]` + ere(model) + `['"]`
		assigns := `^[[:space:]]+` + field + `[[:space:]]*=[[:space:]]*fields\.`
		var lines []string
		for _, s := range sources(w, args) {
			// The classes of the model, by file: a file can hold other models.
			models, _, err := w.Search(ctx, s, declares, false, []string{"*.py"}, 4*maxMatches)
			if err != nil {
				return "", err
			}
			classes := map[string]bool{}
			for _, m := range models {
				classes[m.Path+"\n"+classAt(w, s, m.Path, m.Line)] = true
			}
			fields, more, err := w.Search(ctx, s, assigns, false, []string{"*.py"}, 4*maxMatches)
			if err != nil {
				return "", err
			}
			for _, m := range fields {
				class := classAt(w, s, m.Path, m.Line)
				if !classes[m.Path+"\n"+class] {
					continue
				}
				lines = append(lines, fmt.Sprintf("  %s/%s:%d class %s: %s", s.Folder, m.Path, m.Line, class, short(m.Text)))
			}
			if more {
				lines = append(lines, "  "+s.Folder+": more fields of that name than read, narrow with search")
			}
		}
		return report(model+"."+field, map[string][]string{"Declared in": lines}, []string{"Declared in"}), nil
	},
}

var dependsTool = tools.Tool{
	Name: "odoo_depends",
	Description: "Reads the manifest of an Odoo module: the modules it depends on, and the modules of the check's code " +
		"folders that depend on it directly. Use it to know whether code may rely on another module, and which modules " +
		"a change can break.",
	Parameters: []tools.Parameter{{Name: "module", Type: "string", Description: "Technical name of the module, such as sale_stock.", Required: true}},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		module := args.String("module")
		if !fieldName.MatchString(module) {
			return "", fmt.Errorf("Invalid module name %q: give its technical name, such as sale_stock.", module)
		}
		groups := map[string][]string{}
		for _, s := range sources(w, args) {
			own, _, err := w.Search(ctx, s, ".", false, []string{module + "/__manifest__.py", "*/" + module + "/__manifest__.py"}, 1)
			if err != nil {
				return "", err
			}
			if len(own) > 0 {
				line := fmt.Sprintf("  %s/%s: ", s.Folder, own[0].Path)
				if depends, ok := manifestDepends(w, s, own[0].Path); !ok {
					line += "its depends list couldn't be read"
				} else if len(depends) == 0 {
					line += "no dependency besides base"
				} else {
					line += strings.Join(depends, ", ")
				}
				groups["Depends on"] = append(groups["Depends on"], line)
			}
			// Manifests that name the module, then those that name it in depends.
			named, more, err := w.Search(ctx, s, `['"]`+module+`['"]`, false, []string{"*__manifest__.py"}, 4*maxMatches)
			if err != nil {
				return "", err
			}
			seen := map[string]bool{}
			for _, m := range named {
				if seen[m.Path] {
					continue
				}
				seen[m.Path] = true
				if depends, _ := manifestDepends(w, s, m.Path); slices.Contains(depends, module) {
					groups["Required by"] = append(groups["Required by"], fmt.Sprintf("  %s (%s/%s)", path.Base(path.Dir(m.Path)), s.Folder, m.Path))
				}
			}
			if more {
				groups["More"] = append(groups["More"], "  "+s.Folder+": more manifests name it than read")
			}
		}
		return report(module, groups, []string{"Depends on", "Required by", "More"}), nil
	},
}

// manifestDepends reads the depends list of a manifest, and whether there
// was one to read.
func manifestDepends(w *tools.Workspace, s tools.Source, file string) ([]string, bool) {
	content, err := w.ReadHead(s, file)
	if err != nil {
		return nil, false
	}
	list := dependsList.FindSubmatch(content)
	if list == nil {
		// A module without the key depends on base alone.
		return nil, true
	}
	var depends []string
	for _, name := range quotedName.FindAllSubmatch(list[1], -1) {
		depends = append(depends, string(name[1]))
	}
	return depends, true
}

var accessTool = tools.Tool{
	Name: "odoo_access",
	Description: "Lists the access rights of an Odoo model (its rows in ir.model.access.csv files: id, name, model, group, " +
		"then read, write, create and unlink) and the security data that names it, such as record rules, in every code " +
		"folder of the check. Use it to check that a new model has access rights, and who can write a model.",
	Parameters: []tools.Parameter{{Name: "model", Type: "string", Description: "Technical name, such as sale.order.", Required: true}},
	Run: func(ctx context.Context, w *tools.Workspace, args tools.Arguments) (string, error) {
		model := args.String("model")
		if !modelName.MatchString(model) {
			return "", fmt.Errorf("Invalid model name %q: give its technical name, such as sale.order.", model)
		}
		// The XML ID Odoo gives the model: model_sale_order for sale.order.
		pattern := `(^|[^A-Za-z0-9_])model_` + strings.ReplaceAll(model, ".", "_") + `($|[^A-Za-z0-9_])`
		groups := map[string][]string{}
		for _, s := range sources(w, args) {
			for kind, paths := range map[string][]string{
				"Access rights": {"*ir.model.access.csv"},
				"Security data": {"*/security/*.xml", "security/*.xml"},
			} {
				matches, more, err := w.Search(ctx, s, pattern, false, paths, maxMatches)
				if err != nil {
					return "", err
				}
				for _, m := range matches {
					groups[kind] = append(groups[kind], fmt.Sprintf("  %s/%s:%d: %s", s.Folder, m.Path, m.Line, short(m.Text)))
				}
				if more {
					groups["More"] = append(groups["More"], "  "+s.Folder+": more than read, narrow with search")
				}
			}
		}
		if len(groups["Access rights"]) == 0 && len(groups["Security data"]) == 0 {
			return "No access right or security data names " + model + ": a model without a row in ir.model.access.csv can only be read by the superuser.", nil
		}
		return report(model, groups, []string{"Access rights", "Security data", "More"}), nil
	},
}

// sources are the code folders a tool searches: the one named, or all.
func sources(w *tools.Workspace, args tools.Arguments) []tools.Source {
	if name := args.String("repository"); name != "" {
		if s, err := w.Source(name); err == nil {
			return []tools.Source{s}
		}
	}
	return w.Sources
}

// modulePaths limits a search to the files of a module with an extension,
// wherever the module is: at the top of Enterprise or under addons/.
func modulePaths(module, ext string) []string {
	if module == "" {
		return []string{"*." + ext}
	}
	return []string{module + "/*." + ext, "*/" + module + "/*." + ext}
}

// classAt returns the Python class around a line of a file at the head.
func classAt(w *tools.Workspace, s tools.Source, file string, line int) string {
	content, err := w.ReadHead(s, file)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(content), "\n")
	for i := min(line, len(lines)) - 1; i >= 0; i-- {
		if match := classLine.FindStringSubmatch(lines[i]); match != nil {
			return match[1]
		}
	}
	return ""
}

// describeView reads the record around a view's model field: its XML ID,
// in its module, and the view it inherits.
func describeView(w *tools.Workspace, s tools.Source, m tools.Match) string {
	text := fmt.Sprintf("%s/%s:%d", s.Folder, m.Path, m.Line)
	content, err := w.ReadHead(s, m.Path)
	if err != nil {
		return text
	}
	lines := strings.Split(string(content), "\n")
	at := min(m.Line, len(lines)) - 1
	for i := at; i >= max(0, at-20); i-- {
		if match := recordID.FindStringSubmatch(lines[i]); match != nil {
			id := match[1]
			if !strings.Contains(id, ".") {
				if module := moduleOf(w, s, m.Path); module != "" {
					id = module + "." + id
				}
			}
			text += " " + id
			break
		}
	}
	for i := at; i < min(len(lines), at+20); i++ {
		if strings.Contains(lines[i], "</record>") {
			break
		}
		if match := inheritID.FindStringSubmatch(lines[i]); match != nil {
			text += " (inherits " + match[1] + ")"
			break
		}
	}
	return text
}

// moduleOf returns the Odoo module a file belongs to: the nearest folder
// with a __manifest__.py.
func moduleOf(w *tools.Workspace, s tools.Source, file string) string {
	for dir := path.Dir(file); dir != "." && dir != "/"; dir = path.Dir(dir) {
		manifest := filepath.Join(w.Folder(s), filepath.FromSlash(dir), "__manifest__.py")
		if _, err := os.Stat(manifest); err == nil {
			return path.Base(dir)
		} else if !errors.Is(err, os.ErrNotExist) {
			return ""
		}
	}
	return ""
}

func short(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 200 {
		return text[:200] + "…"
	}
	return text
}

// report writes the groups that have lines, in order.
func report(subject string, groups map[string][]string, order []string) string {
	var b strings.Builder
	for _, kind := range order {
		if lines := groups[kind]; len(lines) > 0 {
			fmt.Fprintf(&b, "%s:\n%s\n", kind, strings.Join(lines, "\n"))
		}
	}
	if b.Len() == 0 {
		return "Nothing found for " + subject + "."
	}
	return subject + "\n" + b.String()
}
