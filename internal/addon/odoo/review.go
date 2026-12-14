package odoo

import (
	_ "embed"
	"path"
	"strings"

	"obvizard/internal/github"
)

//go:embed instructions.md
var instructions string

// Instructions guides the review of Odoo pull requests: where Odoo code
// usually breaks, and which of its tools answer each question.
func (Addon) Instructions(pulls []github.PullRequest) string {
	for _, pr := range pulls {
		if isOdoo(pr) {
			return instructions
		}
	}
	return ""
}

// Ignored leaves out translations, vendored libraries and minified files of
// Odoo pull requests.
func (Addon) Ignored(pr github.PullRequest, file string) bool {
	if !isOdoo(pr) {
		return false
	}
	name := path.Base(file)
	if strings.HasSuffix(name, ".min.js") || strings.HasSuffix(name, ".min.css") {
		return true
	}
	parts := strings.Split(path.Dir(file), "/")
	for i, part := range parts {
		switch part {
		case "i18n", "i18n_extra":
			if strings.HasSuffix(name, ".po") || strings.HasSuffix(name, ".pot") {
				return true
			}
		case "lib":
			// static/lib/ of a module, not a Python package named lib.
			if i > 0 && parts[i-1] == "static" {
				return true
			}
		}
	}
	return false
}
