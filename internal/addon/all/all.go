// Package all lists the addons Obvizard uses. To add an integration, write
// its package under internal/addon and add it here: nothing else changes.
package all

import (
	"obvizard/internal/addon"
	"obvizard/internal/addon/odoo"
)

// Addons are the families of repositories Obvizard adapts its checks to.
func Addons() addon.Set {
	return addon.Set{odoo.Addon{}}
}
