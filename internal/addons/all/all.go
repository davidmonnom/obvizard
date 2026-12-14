// Package all lists the addons Obvizard uses. To add an integration, write
// its package under internal/addons and add it here: nothing else changes.
package all

import (
	"obvizard/internal/addons"
	"obvizard/internal/addons/odoo"
)

// Addons are the families of repositories Obvizard adapts its checks to.
func Addons() addons.Set {
	return addons.Set{odoo.Addon{}}
}
