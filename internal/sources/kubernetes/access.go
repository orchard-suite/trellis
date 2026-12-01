package kubernetes

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/orchard-suite/trellis/internal/estate"
)

// The access read: who the cluster's role bindings let write, and where.
// Each subject a binding names (a service account, a user, or a group) is
// a principal, with every rule that lets it change something outside its
// own namespace. A rule only reads what a principal may do, and the pack
// decides what of it is a write that matters.

// Role is a ClusterRole or a Role.
type Role struct {
	Metadata ObjectMeta   `json:"metadata"`
	Rules    []PolicyRule `json:"rules"`
}

// PolicyRule is one rule of a role.
type PolicyRule struct {
	Verbs           []string `json:"verbs"`
	APIGroups       []string `json:"apiGroups"`
	Resources       []string `json:"resources"`
	ResourceNames   []string `json:"resourceNames"`
	NonResourceURLs []string `json:"nonResourceURLs"`
}

// Binding is a ClusterRoleBinding or a RoleBinding.
type Binding struct {
	Metadata ObjectMeta `json:"metadata"`
	RoleRef  struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"roleRef"`
	Subjects []BindingSubject `json:"subjects"`
}

// BindingSubject is who a binding names.
type BindingSubject struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// Access is what the RBAC API returned.
type Access struct {
	ClusterRoles        []Role
	Roles               []Role
	ClusterRoleBindings []Binding
	RoleBindings        []Binding
}

// Grant is one rule that lets a principal change something: its verbs
// that change, what it is on, where, and the binding and role it comes
// through, with the binding's labels and annotations, which say what made
// it. Namespace is "*" for every namespace and the cluster's own
// resources.
type Grant struct {
	Verbs              []string          `json:"verbs"`
	APIGroups          []string          `json:"api_groups"`
	Resources          []string          `json:"resources"`
	ResourceNames      []string          `json:"resource_names"`
	Namespace          string            `json:"namespace"`
	Binding            string            `json:"binding"`
	Role               string            `json:"role"`
	BindingLabels      map[string]string `json:"binding_labels"`
	BindingAnnotations map[string]string `json:"binding_annotations"`
}

// Principal is the cluster_access fact: who it is, the labels and
// annotations of its own namespace, the names it is known by where the
// cluster's impersonation rules give one, every user extra those rules let
// a proxy claim for it (by the extra's key), the users it may act as by
// impersonating them (by those names where given, else by user), and its
// grants that change something outside its own namespace.
type Principal struct {
	Cluster     string              `json:"cluster"`
	Kind        string              `json:"kind"`
	Namespace   string              `json:"namespace"`
	Name        string              `json:"name"`
	Labels      map[string]string   `json:"labels"`
	Annotations map[string]string   `json:"annotations"`
	Aliases     []string            `json:"aliases"`
	Extras      map[string][]string `json:"extras"`
	ActsAs      []string            `json:"acts_as"`
	Writes      []Grant             `json:"writes"`
}

// changing are the verbs that change something, or that let their holder
// gain rights it does not have (bind, escalate, impersonate).
var changing = map[string]bool{"*": true, "create": true, "update": true, "patch": true, "delete": true, "deletecollection": true, "bind": true, "escalate": true, "impersonate": true}

// noisy annotations are copies of a whole object, never a fact about it.
var noisy = map[string]bool{"kubectl.kubernetes.io/last-applied-configuration": true, "objectset.rio.cattle.io/applied": true}

// withoutNoise copies an object's labels or annotations, leaving out the noisy ones.
func withoutNoise(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if !noisy[k] {
			out[k] = v
		}
	}
	return out
}

// readAccess reads the RBAC API and shapes it. A cluster that refuses the
// read is a gap on every principal, never a failed run.
func (p *Provider) readAccess(ctx context.Context, e *estate.Writer, namespaces []Namespace) error {
	var a Access
	reads := []struct {
		path string
		out  any
	}{
		{"/apis/rbac.authorization.k8s.io/v1/clusterroles", &a.ClusterRoles},
		{"/apis/rbac.authorization.k8s.io/v1/roles", &a.Roles},
		{"/apis/rbac.authorization.k8s.io/v1/clusterrolebindings", &a.ClusterRoleBindings},
		{"/apis/rbac.authorization.k8s.io/v1/rolebindings", &a.RoleBindings},
	}
	for _, r := range reads {
		if err := p.client.List(ctx, r.path, r.out); err != nil {
			e.Gap("principal", "cluster_access", fmt.Sprintf("the role bindings were not read: %v", err))
			p.log.WarnContext(ctx, "role bindings not read", "error", err)
			return nil
		}
	}
	n, err := ShapeAccess(e, p.cluster, a, namespaces)
	if err != nil {
		return err
	}
	p.log.InfoContext(ctx, "kubernetes access read", "principals", n, "bindings", len(a.ClusterRoleBindings)+len(a.RoleBindings))
	return nil
}

// ShapeAccess is a pure function from the RBAC objects and the namespaces
// to one principal subject per binding subject. A binding to a role that is
// not there grants nothing, as the API server reads it.
func ShapeAccess(e *estate.Writer, cluster string, a Access, namespaces []Namespace) (int, error) {
	clusterRoles := map[string][]PolicyRule{}
	for _, r := range a.ClusterRoles {
		clusterRoles[r.Metadata.Name] = r.Rules
	}
	roles := map[string][]PolicyRule{}
	for _, r := range a.Roles {
		roles[r.Metadata.Namespace+"/"+r.Metadata.Name] = r.Rules
	}
	nsMeta := map[string]Namespace{}
	for _, n := range namespaces {
		nsMeta[n.Metadata.Name] = n
	}

	type binding struct {
		b         Binding
		namespace string // "" for a ClusterRoleBinding
	}
	var all []binding
	for _, b := range a.ClusterRoleBindings {
		all = append(all, binding{b, ""})
	}
	for _, b := range a.RoleBindings {
		all = append(all, binding{b, b.Metadata.Namespace})
	}
	rulesOf := func(bd binding) []PolicyRule {
		if bd.b.RoleRef.Kind == "Role" {
			return roles[bd.namespace+"/"+bd.b.RoleRef.Name]
		}
		return clusterRoles[bd.b.RoleRef.Name]
	}

	byKey := map[string]*Principal{}
	aliases := map[string]map[string]bool{}
	extras := map[string]map[string]map[string]bool{}
	for _, bd := range all {
		rules := rulesOf(bd)
		bindingName := "ClusterRoleBinding/" + bd.b.Metadata.Name
		if bd.namespace != "" {
			bindingName = "RoleBinding/" + bd.namespace + "/" + bd.b.Metadata.Name
		}
		roleName := bd.b.RoleRef.Kind + "/" + bd.b.RoleRef.Name
		// A role that lets its holder impersonate one user with the extra
		// username names that user: the name a sign-in proxy gives it. Every
		// extra it may claim with names is said of that user too.
		var users, names []string
		claims := map[string][]string{}
		for _, r := range rules {
			if !hasAny(r.Verbs, "impersonate", "*") {
				continue
			}
			for _, res := range r.Resources {
				switch {
				case res == "users":
					users = append(users, r.ResourceNames...)
				case strings.HasPrefix(res, "userextras/"):
					key := strings.TrimPrefix(res, "userextras/")
					claims[key] = append(claims[key], r.ResourceNames...)
					if key == "username" {
						names = append(names, r.ResourceNames...)
					}
				}
			}
		}
		if len(users) == 1 {
			k := principalKey(cluster, "User", "", users[0])
			if len(names) > 0 && aliases[k] == nil {
				aliases[k] = map[string]bool{}
			}
			for _, n := range names {
				aliases[k][n] = true
			}
			for key, vals := range claims {
				if len(vals) == 0 {
					continue
				}
				if extras[k] == nil {
					extras[k] = map[string]map[string]bool{}
				}
				if extras[k][key] == nil {
					extras[k][key] = map[string]bool{}
				}
				for _, v := range vals {
					extras[k][key][v] = true
				}
			}
		}
		bindingLabels, bindingAnnotations := withoutNoise(bd.b.Metadata.Labels), withoutNoise(bd.b.Metadata.Annotations)
		actsAs := users
		if len(users) == 1 && len(names) > 0 {
			actsAs = names
		}
		for _, s := range bd.b.Subjects {
			ns := ""
			if s.Kind == "ServiceAccount" {
				ns = s.Namespace
				if ns == "" {
					ns = bd.namespace
				}
			}
			key := principalKey(cluster, s.Kind, ns, s.Name)
			pr, ok := byKey[key]
			if !ok {
				pr = &Principal{Cluster: cluster, Kind: s.Kind, Namespace: ns, Name: s.Name, Labels: map[string]string{}, Annotations: map[string]string{}, Aliases: []string{}, Extras: map[string][]string{}, ActsAs: []string{}, Writes: []Grant{}}
				if n, ok := nsMeta[ns]; ok && ns != "" {
					pr.Labels = withoutNoise(n.Metadata.Labels)
					pr.Annotations = withoutNoise(n.Metadata.Annotations)
				}
				byKey[key] = pr
			}
			for _, a := range actsAs {
				if !hasAny(pr.ActsAs, a) {
					pr.ActsAs = append(pr.ActsAs, a)
				}
			}
			if s.Kind == "ServiceAccount" && bd.namespace != "" && bd.namespace == ns {
				continue // its own namespace
			}
			where := bd.namespace
			if where == "" {
				where = "*"
			}
			for _, r := range rules {
				var verbs []string
				for _, v := range r.Verbs {
					if changing[v] {
						verbs = append(verbs, v)
					}
				}
				if len(verbs) == 0 || len(r.Resources) == 0 {
					continue
				}
				pr.Writes = append(pr.Writes, Grant{Verbs: verbs, APIGroups: orEmpty(r.APIGroups), Resources: r.Resources, ResourceNames: orEmpty(r.ResourceNames), Namespace: where, Binding: bindingName, Role: roleName, BindingLabels: bindingLabels, BindingAnnotations: bindingAnnotations})
			}
		}
	}

	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		pr := byKey[k]
		for n := range aliases[k] {
			pr.Aliases = append(pr.Aliases, n)
		}
		sort.Strings(pr.Aliases)
		for key, vals := range extras[k] {
			for v := range vals {
				pr.Extras[key] = append(pr.Extras[key], v)
			}
			sort.Strings(pr.Extras[key])
		}
		sort.Strings(pr.ActsAs)
		title := pr.Name
		if pr.Namespace != "" {
			title = pr.Namespace + "/" + pr.Name
		}
		h := e.Subject("principal", k, title)
		if err := h.Set("principal", map[string]any{"system": "kubernetes"}); err != nil {
			return 0, err
		}
		if err := h.Set("cluster_access", pr); err != nil {
			return 0, err
		}
	}
	return len(keys), nil
}

// principalKey is <cluster>/<kind>/<namespace>/<name>, the namespace left
// out for a user or a group.
func principalKey(cluster, kind, ns, name string) string {
	if ns == "" {
		return strings.Join([]string{cluster, kind, name}, "/")
	}
	return strings.Join([]string{cluster, kind, ns, name}, "/")
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func hasAny(list []string, want ...string) bool {
	for _, x := range list {
		for _, w := range want {
			if x == w {
				return true
			}
		}
	}
	return false
}
