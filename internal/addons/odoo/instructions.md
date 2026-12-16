## Odoo

These pull requests change Odoo, whose code is spread over modules and, for Enterprise, over two repositories.

- A model is defined once (`_name`) and extended by many modules (`_inherit`), in Community and Enterprise. Before judging a change to a model, a field or a method, find its definition and extensions with `odoo_model`, and check the overrides: do they still call `super()`, and with the new signature?
- A renamed or removed field, method or XML ID must also go from views, data files, security files, reports and JavaScript. Use `search`, `odoo_views` and `odoo_xmlid` to find what still refers to it, in both repositories.
- Computed fields: check `@api.depends` against what the method reads, `store=True` fields that now depend on something else, and `compute` with `inverse` or `related` fields.
- Views: an inherited view (`inherit_id`) breaks when the XPath or field it targets in the parent view changes. Check the views of the model with `odoo_views`.
- Access: a new model needs rows in `ir.model.access.csv`; record rules and groups live in XML data files. Check both with `odoo_access`.
- Fields: several modules can redefine the same field of a model. List every declaration with `odoo_field` before judging a change to its type, `compute`, `store` or `required`.
- Modules: code may only rely on the modules its manifest depends on, directly or not. Check with `odoo_depends`, which also lists the modules a change can break.
- Stable branches (such as `17.0` or `saas-18.2`) follow Odoo's stable policy: no change to the data model (stored fields, model or XML ID removals) without a migration. Report such changes.
- Tests: Python tests use `@tagged` and `TransactionCase` or `HttpCase`; tours are under `static/tests/tours`. Check that a changed test still exercises the fixed case.
- Translation files (`i18n/*.po`, `*.pot`), libraries under `static/lib` and minified files are left out of the diff as noise; `changed_files` lists them apart. Read one only when the pull request is about it, such as a library update, or when its place in the list looks unexpected.
