package admin

import (
	"fmt"
	"net/http"

	op "github.com/notshekhar/helm/internal/operator"
)

// route is one admin endpoint. Mutating routes (anything but GET) record
// action in the audit log; a route with no permission is public — only
// signing in is.
type route struct {
	method, path string
	perm         op.Permission // "" = public
	stepUp       bool
	action       string
	// selfAudited routes write their own entry and keep their effects on
	// failure: a failed login must still count towards a lockout.
	selfAudited bool
	// reloads routes edit the snapshot's config: the edit is checked
	// before it commits, and helm serves it from the next request.
	reloads bool
	// safe POSTs (a dry run) change nothing: no transaction, no audit.
	safe   bool
	handle func(*call) (any, error)
}

func (r route) mutating() bool { return r.method != http.MethodGet && !r.safe }

// routes is the admin API. The permission matrix test walks it, so a new
// route is tested for every role the moment it's added.
var routes = []route{
	{method: "POST", path: "/admin/setup", action: "setup", selfAudited: true, handle: setup},
	{method: "POST", path: "/admin/login", action: "login", selfAudited: true, handle: login},

	{method: "GET", path: "/admin/me", perm: op.Self, handle: me},
	{method: "POST", path: "/admin/logout", perm: op.Self, action: "logout", handle: logout},
	{method: "POST", path: "/admin/step-up", perm: op.Self, action: "step_up", selfAudited: true, handle: stepUp},
	{method: "POST", path: "/admin/me/password", perm: op.Self, action: "operator.password.change", handle: changePassword},
	{method: "POST", path: "/admin/me/2fa", perm: op.Self, stepUp: true, action: "operator.2fa.begin", handle: beginTwoFactor},
	{method: "POST", path: "/admin/me/2fa/confirm", perm: op.Self, action: "operator.2fa.on", handle: confirmTwoFactor},
	{method: "DELETE", path: "/admin/me/2fa", perm: op.Self, stepUp: true, action: "operator.2fa.off", handle: disableTwoFactor},
	{method: "GET", path: "/admin/me/sessions", perm: op.Self, handle: sessions},
	{method: "DELETE", path: "/admin/me/sessions/{id}", perm: op.Self, action: "session.revoke", handle: revokeSession},
	{method: "GET", path: "/admin/me/tokens", perm: op.Self, handle: tokens},
	{method: "POST", path: "/admin/me/tokens", perm: op.Self, action: "token.create", handle: createToken},
	{method: "DELETE", path: "/admin/me/tokens/{id}", perm: op.Self, action: "token.revoke", handle: revokeToken},

	{method: "GET", path: "/admin/operators", perm: op.OperatorsInvite, handle: listOperators},
	{method: "POST", path: "/admin/operators", perm: op.OperatorsInvite, stepUp: true, action: "operator.invite", handle: invite},
	{method: "PUT", path: "/admin/operators/{id}/role", perm: op.OperatorsInvite, stepUp: true, action: "operator.role.change", handle: setRole},
	{method: "POST", path: "/admin/operators/{id}/deactivate", perm: op.OperatorsManage, stepUp: true, action: "operator.deactivate", handle: deactivate},
	{method: "POST", path: "/admin/operators/{id}/reset-2fa", perm: op.OperatorsManage, stepUp: true, action: "operator.2fa.reset", handle: reset2FA},

	{method: "GET", path: "/admin/snapshot", perm: op.OverviewRead, handle: snapshotStatus},

	{method: "GET", path: "/admin/upstreams", perm: op.UpstreamsRead, handle: listUpstreams},
	// Step-up: a new base URL is where the upstream's key gets sent.
	{method: "PUT", path: "/admin/upstreams/{id}", perm: op.UpstreamsWrite, stepUp: true, action: "upstream.put", reloads: true, handle: putUpstream},
	{method: "PUT", path: "/admin/upstreams/{id}/enabled", perm: op.UpstreamsToggle, action: "upstream.toggle", reloads: true, handle: toggleUpstream},
	{method: "POST", path: "/admin/upstreams/{id}/test", perm: op.UpstreamsToggle, safe: true, handle: testUpstream},
	{method: "GET", path: "/admin/upstreams/{id}/models", perm: op.UpstreamsRead, handle: listUpstreamModels},
	{method: "PUT", path: "/admin/upstreams/{id}/models/{model...}", perm: op.CatalogWrite, action: "upstream.model.put", reloads: true, handle: putUpstreamModel},
	{method: "DELETE", path: "/admin/upstreams/{id}/models/{model...}", perm: op.CatalogWrite, action: "upstream.model.delete", reloads: true, handle: deleteUpstreamModel},
	{method: "GET", path: "/admin/credentials", perm: op.UpstreamsRead, handle: listCredentials},
	{method: "PUT", path: "/admin/upstreams/{id}/credential", perm: op.CredentialsWrite, stepUp: true, action: "credential.replace", reloads: true, handle: putCredential},

	{method: "GET", path: "/admin/policies", perm: op.PoliciesRead, handle: listPolicies},
	{method: "GET", path: "/admin/policies/{name}", perm: op.PoliciesRead, handle: getPolicy},
	{method: "PUT", path: "/admin/policies/{name}", perm: op.PoliciesWrite, action: "policy.save", reloads: true, handle: savePolicy},
	{method: "GET", path: "/admin/policies/{name}/versions", perm: op.PoliciesRead, handle: policyVersions},
	{method: "GET", path: "/admin/policies/inline", perm: op.PoliciesRead, handle: listInline},
	{method: "POST", path: "/admin/policies/inline/{hash}/promote", perm: op.PoliciesWrite, action: "policy.promote", reloads: true, handle: promoteInline},
	{method: "POST", path: "/admin/policies/{name}/dry-run", perm: op.PoliciesDryRun, safe: true, handle: dryRun},
	{method: "POST", path: "/admin/policies/{name}/rollback", perm: op.PoliciesWrite, action: "policy.rollback", reloads: true, handle: rollbackPolicy},

	{method: "GET", path: "/admin/callers", perm: op.CallersRead, handle: listCallers},
	{method: "PUT", path: "/admin/callers/{id}", perm: op.CallersWrite, stepUp: true, action: "caller.put", reloads: true, handle: putCaller},
	{method: "POST", path: "/admin/callers/{id}/secrets", perm: op.CallersSecrets, stepUp: true, action: "caller.secret.add", reloads: true, handle: addCallerSecret},
	{method: "DELETE", path: "/admin/callers/{id}/secrets/{n}", perm: op.CallersSecrets, stepUp: true, action: "caller.secret.remove", reloads: true, handle: removeCallerSecret},

	{method: "GET", path: "/admin/health", perm: op.HealthRead, handle: listHealth},
	{method: "POST", path: "/admin/health/reset", perm: op.HealthReset, action: "health.reset", handle: resetHealth},
	{method: "GET", path: "/admin/catalog", perm: op.CatalogRead, handle: catalogView},
	{method: "POST", path: "/admin/catalog/reload", perm: op.CatalogReload, action: "catalog.reload", handle: reloadCatalog},
	{method: "GET", path: "/admin/catalog/overrides", perm: op.CatalogRead, handle: listOverrides},
	// The key holds "/" and "@" (model:x/y, endpoint:x/y@up), so it's the rest of the path.
	{method: "PUT", path: "/admin/catalog/overrides/{key...}", perm: op.CatalogWrite, action: "catalog.override.put", reloads: true, handle: putOverride},
	{method: "DELETE", path: "/admin/catalog/overrides/{key...}", perm: op.CatalogWrite, action: "catalog.override.delete", reloads: true, handle: deleteOverride},
	{method: "GET", path: "/admin/usage", perm: op.UsageRead, handle: recentUsage},
	{method: "GET", path: "/admin/usage/summary", perm: op.UsageRead, handle: usageSummary},
	{method: "GET", path: "/admin/usage/live", perm: op.UsageRead, handle: usageLive},

	{method: "GET", path: "/admin/audit", perm: op.AuditRead, handle: listAudit},
}

// checkRoutes is run at boot: a route the table can't enforce is a bug,
// not something to discover in production.
func checkRoutes(rs []route) error {
	seen := map[string]bool{}
	for _, r := range rs {
		key := r.method + " " + r.path
		switch {
		case seen[key]:
			return fmt.Errorf("admin route %s is declared twice", key)
		case r.perm != "" && !r.perm.Known():
			return fmt.Errorf("admin route %s needs unknown permission %q", key, r.perm)
		case r.perm == "" && !r.selfAudited:
			return fmt.Errorf("admin route %s is public but isn't a sign-in route", key)
		case r.mutating() && r.action == "":
			return fmt.Errorf("admin route %s changes things but records no audit action", key)
		case r.safe && (r.method == http.MethodGet || r.reloads || r.action != ""):
			return fmt.Errorf("admin route %s is safe, so it may only be a POST that records nothing", key)
		case r.reloads && !r.mutating():
			return fmt.Errorf("admin route %s reloads but changes nothing", key)
		case r.handle == nil:
			return fmt.Errorf("admin route %s has no handler", key)
		}
		seen[key] = true
	}
	return nil
}

// Handler serves the admin API, or fails if the route table is wrong.
func Handler(d Deps) (http.Handler, error) {
	if err := checkRoutes(routes); err != nil {
		return nil, err
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	limiter := newLoginLimiter(d.Now)
	for _, r := range routes {
		mux.Handle(r.method+" "+r.path, serve(d, r, limiter))
	}
	mux.Handle("/admin/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such admin endpoint")
	}))
	return mux, nil
}
