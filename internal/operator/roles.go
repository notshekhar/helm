// Package operator is helm's people: accounts, roles, sessions, personal
// access tokens, TOTP and lockout (docs/helm/operators.md). Operators
// manage helm through /admin; they never call /v1, and callers never
// reach /admin.
package operator

import "slices"

// Role is one of four fixed roles, each a superset of the one before.
type Role string

const (
	Viewer   Role = "viewer"
	Operator Role = "operator"
	Admin    Role = "admin"
	Owner    Role = "owner"
)

// Roles in ascending order of power.
var Roles = []Role{Viewer, Operator, Admin, Owner}

func (r Role) Valid() bool { return slices.Contains(Roles, r) }

func (r Role) rank() int { return slices.Index(Roles, r) }

// AtLeast reports whether r has everything other has.
func (r Role) AtLeast(other Role) bool { return r.rank() >= other.rank() }

// Lower of two roles: what a token may do is the least of its own role
// and its operator's current one, so demoting a person demotes their
// tokens too.
func Lower(a, b Role) Role {
	if a.rank() < b.rank() {
		return a
	}
	return b
}

// Permission names one thing an operator may do.
type Permission string

const (
	OverviewRead     Permission = "overview:read"
	HealthRead       Permission = "health:read"
	UsageRead        Permission = "usage:read"
	CatalogRead      Permission = "catalog:read"
	PoliciesRead     Permission = "policies:read"
	UpstreamsRead    Permission = "upstreams:read"
	CallersRead      Permission = "callers:read"
	PoliciesDryRun   Permission = "policies:dryrun"
	HealthReset      Permission = "health:reset"
	CatalogReload    Permission = "catalog:reload"
	PoliciesWrite    Permission = "policies:write"
	CatalogWrite     Permission = "catalog:write"
	UpstreamsToggle  Permission = "upstreams:toggle"
	UpstreamsWrite   Permission = "upstreams:write"
	CredentialsWrite Permission = "credentials:write"
	CallersWrite     Permission = "callers:write"
	CallersSecrets   Permission = "callers:secrets"
	UsageExport      Permission = "usage:export"
	AuditRead        Permission = "audit:read"
	OperatorsInvite  Permission = "operators:invite"
	OperatorsManage  Permission = "operators:manage"
	SettingsWrite    Permission = "settings:write"
	// Self is what every signed-in person may do to their own account:
	// password, 2FA, sessions, tokens.
	Self Permission = "self"
)

// minimum is the lowest role holding each permission — the table in
// operators.md#roles, read by column.
var minimum = map[Permission]Role{
	Self: Viewer, OverviewRead: Viewer, HealthRead: Viewer, UsageRead: Viewer, CatalogRead: Viewer,
	PoliciesRead: Viewer, UpstreamsRead: Viewer, CallersRead: Viewer, PoliciesDryRun: Viewer,

	HealthReset: Operator, CatalogReload: Operator, PoliciesWrite: Operator,
	CatalogWrite: Operator, UpstreamsToggle: Operator,

	UpstreamsWrite: Admin, CredentialsWrite: Admin, CallersWrite: Admin, CallersSecrets: Admin,
	UsageExport: Admin, AuditRead: Admin, OperatorsInvite: Admin,

	OperatorsManage: Owner, SettingsWrite: Owner,
}

// Known reports whether p is a permission at all; the admin route table
// refuses to boot with an unknown one.
func (p Permission) Known() bool {
	_, ok := minimum[p]
	return ok
}

// Can reports whether role r holds permission p.
func (r Role) Can(p Permission) bool {
	min, ok := minimum[p]
	return ok && r.AtLeast(min)
}

// Permissions lists everything r may do, sorted; the dashboard shows
// only the actions in it, so it never keeps a copy of this table.
func (r Role) Permissions() []Permission {
	var out []Permission
	for p := range minimum {
		if r.Can(p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// CanGrant reports whether someone with role actor may give a person
// role target: owners grant anything, admins at most operator.
func (actor Role) CanGrant(target Role) bool {
	switch actor {
	case Owner:
		return target.Valid()
	case Admin:
		return target == Viewer || target == Operator
	}
	return false
}
