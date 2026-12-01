package kubernetes

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
)

func accessFixture() (Access, []Namespace) {
	var a Access
	must := func(s string, out any) {
		if err := json.Unmarshal([]byte(s), out); err != nil {
			panic(err)
		}
	}
	must(`[
	 {"metadata":{"name":"deployer"},"rules":[{"verbs":["get","list","patch"],"apiGroups":["apps"],"resources":["deployments"]},{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]},
	 {"metadata":{"name":"reader"},"rules":[{"verbs":["get","list","watch"],"apiGroups":["*"],"resources":["*"]}]},
	 {"metadata":{"name":"impersonate-ops"},"rules":[{"verbs":["impersonate"],"apiGroups":[""],"resources":["users"],"resourceNames":["u-1"]},{"verbs":["impersonate"],"apiGroups":["authentication.k8s.io"],"resources":["userextras/username"],"resourceNames":["ops-agent"]},{"verbs":["impersonate"],"apiGroups":["authentication.k8s.io"],"resources":["userextras/principalid"],"resourceNames":["system://cluster-a","local://u-1"]},{"verbs":["impersonate"],"apiGroups":["authentication.k8s.io"],"resources":["userextras/requesthost"]}]},
	 {"metadata":{"name":"health"},"rules":[{"verbs":["get"],"nonResourceURLs":["/healthz"]}]}
	]`, &a.ClusterRoles)
	must(`[{"metadata":{"name":"own","namespace":"apps"},"rules":[{"verbs":["create","delete"],"apiGroups":[""],"resources":["configmaps"]}]}]`, &a.Roles)
	must(`[
	 {"metadata":{"name":"web-deploys","labels":{"example.test/bootstrapping":"defaults"},"annotations":{"argocd.argoproj.io/tracking-id":"platform-web:rbac.authorization.k8s.io/ClusterRoleBinding:/web-deploys","objectset.rio.cattle.io/applied":"H4sI"}},"roleRef":{"kind":"ClusterRole","name":"deployer"},"subjects":[{"kind":"ServiceAccount","name":"web","namespace":"apps"}]},
	 {"metadata":{"name":"viewers"},"roleRef":{"kind":"ClusterRole","name":"reader"},"subjects":[{"kind":"Group","name":"viewers"},{"kind":"ServiceAccount","name":"reports","namespace":"apps"}]},
	 {"metadata":{"name":"ops-impersonation"},"roleRef":{"kind":"ClusterRole","name":"impersonate-ops"},"subjects":[{"kind":"ServiceAccount","name":"proxy","namespace":"edge"}]},
	 {"metadata":{"name":"gone"},"roleRef":{"kind":"ClusterRole","name":"not-there"},"subjects":[{"kind":"User","name":"u-1"}]}
	]`, &a.ClusterRoleBindings)
	must(`[
	 {"metadata":{"name":"own","namespace":"apps"},"roleRef":{"kind":"Role","name":"own"},"subjects":[{"kind":"ServiceAccount","name":"reports"}]},
	 {"metadata":{"name":"edit","namespace":"billing"},"roleRef":{"kind":"ClusterRole","name":"deployer"},"subjects":[{"kind":"ServiceAccount","name":"reports","namespace":"apps"}]}
	]`, &a.RoleBindings)
	ns := []Namespace{
		{Metadata: ObjectMeta{Name: "apps", Labels: map[string]string{"team": "web"}, Annotations: map[string]string{"argocd.argoproj.io/tracking-id": "apps:/Namespace:apps/apps", "kubectl.kubernetes.io/last-applied-configuration": "{}"}}},
		{Metadata: ObjectMeta{Name: "edge"}},
	}
	return a, ns
}

func principal(t *testing.T, e *estate.Estate, key string) Principal {
	t.Helper()
	s, ok := e.Find("principal", key)
	if !ok {
		t.Fatalf("no principal %s", key)
	}
	raw, _ := json.Marshal(s.Facts["cluster_access"].Value)
	var p Principal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShapeAccess(t *testing.T) {
	e := estate.New(time.Now())
	a, ns := accessFixture()
	n, err := ShapeAccess(e.Writer("test"), "cluster-a", a, ns)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("principals: %d, want web, reports, viewers, proxy, u-1", n)
	}

	web := principal(t, e, "cluster-a/ServiceAccount/apps/web")
	if len(web.Writes) != 1 || web.Writes[0].Namespace != "*" || web.Writes[0].Verbs[0] != "patch" || len(web.Writes[0].Verbs) != 1 || web.Writes[0].Binding != "ClusterRoleBinding/web-deploys" {
		t.Errorf("web patches deployments everywhere, and only that changes: %+v", web.Writes)
	}
	if g := web.Writes[0]; g.BindingLabels["example.test/bootstrapping"] != "defaults" || g.BindingAnnotations["argocd.argoproj.io/tracking-id"] == "" {
		t.Errorf("a grant carries what made its binding: %+v", g)
	}
	if _, ok := web.Writes[0].BindingAnnotations["objectset.rio.cattle.io/applied"]; ok {
		t.Error("a copy of the whole binding is not a fact")
	}
	if web.Labels["team"] != "web" || web.Annotations["argocd.argoproj.io/tracking-id"] == "" {
		t.Errorf("web carries its namespace's labels and annotations: %+v", web)
	}
	if _, ok := web.Annotations["kubectl.kubernetes.io/last-applied-configuration"]; ok {
		t.Error("a copy of the whole namespace is not a fact")
	}

	reports := principal(t, e, "cluster-a/ServiceAccount/apps/reports")
	if len(reports.Writes) != 1 || reports.Writes[0].Namespace != "billing" || reports.Writes[0].Binding != "RoleBinding/billing/edit" {
		t.Errorf("reports writes only in billing: its own namespace and a read-only role do not count: %+v", reports.Writes)
	}

	if v := principal(t, e, "cluster-a/Group/viewers"); len(v.Writes) != 0 || v.Namespace != "" {
		t.Errorf("viewers only read: %+v", v)
	}

	proxy := principal(t, e, "cluster-a/ServiceAccount/edge/proxy")
	if len(proxy.Writes) != 4 || proxy.Writes[0].Verbs[0] != "impersonate" {
		t.Errorf("impersonating a user counts as a write: %+v", proxy.Writes)
	}
	if len(proxy.ActsAs) != 1 || proxy.ActsAs[0] != "ops-agent" {
		t.Errorf("proxy acts as the user it impersonates, by the name it gives: %+v", proxy.ActsAs)
	}

	u := principal(t, e, "cluster-a/User/u-1")
	if len(u.Writes) != 0 || len(u.Aliases) != 1 || u.Aliases[0] != "ops-agent" {
		t.Errorf("u-1's role is gone, so it writes nothing, and the impersonation rule names it: %+v", u)
	}
	if ids := u.Extras["principalid"]; len(ids) != 2 || ids[0] != "local://u-1" || ids[1] != "system://cluster-a" {
		t.Errorf("u-1 carries every extra a proxy may claim for it, sorted: %+v", u.Extras)
	}
	if _, ok := u.Extras["requesthost"]; ok {
		t.Errorf("an extra the rule names no value for says nothing: %+v", u.Extras)
	}
	if len(u.Extras["username"]) != 1 {
		t.Errorf("the username extra is an extra too: %+v", u.Extras)
	}
}

func TestAccessRefusedIsAGap(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apis/rbac.authorization.k8s.io/v1/clusterroles" {
			http.Error(w, `{"kind":"Status","code":403}`, http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(Settings{URL: srv.URL, Token: "sa"})
	if err != nil {
		t.Fatal(err)
	}
	c.http = srv.Client()
	e := estate.New(time.Now())
	p := New(c, "cluster-a", slog.New(slog.NewTextHandler(io.Discard, nil))).WithAccess()
	if err := p.Collect(context.Background(), e.Writer("test")); err != nil {
		t.Fatalf("a refused RBAC read must not fail the run: %v", err)
	}
	gaps := e.Gaps()
	if len(gaps) != 1 || gaps[0].Kind != "principal" || gaps[0].Fact != "cluster_access" {
		t.Errorf("gaps: %+v", gaps)
	}
}
