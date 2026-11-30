// Package azureaccess reads who may change what in Azure: every role
// assignment Resource Graph lists, each role's actions read from the
// management API by id (Resource Graph holds only custom roles), and the
// name of each managed identity. Each principal an assignment names is a
// subject, with every grant and the actions in it that change the control
// plane where the grant is. It signs in as the pod's workload identity,
// which needs Reader on what it reads.
package azureaccess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/obs"
	"github.com/orchard-suite/trellis/internal/sources"
)

const (
	assignmentsQuery = `authorizationresources
| where type =~ "microsoft.authorization/roleassignments"
| project id, principal_id = tostring(properties.principalId), principal_type = tostring(properties.principalType), role_id = tostring(properties.roleDefinitionId), scope = tostring(properties.scope)`
	identitiesQuery = `resources
| where type =~ "microsoft.managedidentity/userassignedidentities"
| project id, name, principal_id = tostring(properties.principalId)`
	roleAPI = "2022-04-01"
)

// Source reads the assignments.
type Source struct {
	api   *azure.Management
	scope azure.Scope
	log   *slog.Logger
}

// New makes the source.
func New(api *azure.Management, scope azure.Scope, log *slog.Logger) (*Source, error) {
	if err := scope.Check(); err != nil {
		return nil, fmt.Errorf("azure_access: %w", err)
	}
	return &Source{api: api, scope: scope, log: log}, nil
}

func init() {
	sources.Register("azure_access", func(node *yaml.Node, env sources.Env) (sources.Source, error) {
		var c struct {
			Endpoint    string `yaml:"endpoint"`
			azure.Scope `yaml:",inline"`
		}
		if err := sources.Decode(node, &c); err != nil {
			return nil, err
		}
		id, err := azure.IdentityFromEnv()
		if err != nil {
			return nil, err
		}
		api := azure.NewManagement(c.Endpoint, func(ctx context.Context) (string, error) { return azure.SignIn(ctx, id, azure.ManagementScope) }, obs.Client(60*time.Second))
		return New(api, c.Scope, env.Log)
	})
}

// Facts are what the source writes.
func (s *Source) Facts() []string { return []string{"principal", "cloud_access"} }

// Role is one role definition's permissions, as the management API reads it.
type Role struct {
	Properties struct {
		RoleName    string `json:"roleName"`
		Permissions []struct {
			Actions    []string `json:"actions"`
			NotActions []string `json:"notActions"`
		} `json:"permissions"`
	} `json:"properties"`
}

// Collect reads the assignments, the identities, and every role they name.
func (s *Source) Collect(ctx context.Context, e *estate.Writer) error {
	assignments, err := s.api.Query(ctx, s.scope, assignmentsQuery, "id")
	if err != nil {
		return fmt.Errorf("role assignments: %w", err)
	}
	identities, err := s.api.Query(ctx, s.scope, identitiesQuery, "id")
	if err != nil {
		return fmt.Errorf("managed identities: %w", err)
	}
	roles := map[string]Role{}
	for _, a := range assignments {
		id := str(a["role_id"])
		if id == "" {
			continue
		}
		key := roleKey(id)
		if _, ok := roles[key]; ok {
			continue
		}
		var r Role
		if err := s.api.Get(ctx, id, roleAPI, &r); err != nil {
			if errors.Is(err, azure.ErrNotFound) {
				roles[key] = Role{} // a role that is gone grants nothing
				continue
			}
			return fmt.Errorf("role definition: %w", err)
		}
		roles[key] = r
	}
	n, err := Shape(e, assignments, identities, roles)
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "azure access read", "assignments", len(assignments), "principals", n, "roles", len(roles))
	return nil
}

// Grant is one role assignment: the role, where, and the actions in it
// that change the control plane there. An action is a change unless it
// only reads; at a resource's scope, only actions of that resource's
// provider, or every provider's, can act on it.
type Grant struct {
	Role    string   `json:"role"`
	Scope   string   `json:"scope"`
	Writes  []string `json:"writes"`
	Actions []string `json:"actions"`
}

// Principal is the cloud_access fact.
type Principal struct {
	PrincipalID   string  `json:"principal_id"`
	PrincipalType string  `json:"principal_type"`
	Identity      string  `json:"identity"`
	Grants        []Grant `json:"grants"`
}

// Shape is a pure function from the rows and the roles to one subject per
// principal, keyed azure/<principal id>.
func Shape(e *estate.Writer, assignments, identities []map[string]any, roles map[string]Role) (int, error) {
	names := map[string]string{}
	for _, i := range identities {
		if p := str(i["principal_id"]); p != "" {
			names[p] = str(i["name"])
		}
	}
	byID := map[string]*Principal{}
	for _, a := range assignments {
		pid := str(a["principal_id"])
		if pid == "" {
			continue
		}
		p, ok := byID[pid]
		if !ok {
			p = &Principal{PrincipalID: pid, PrincipalType: str(a["principal_type"]), Identity: names[pid], Grants: []Grant{}}
			byID[pid] = p
		}
		r := roles[roleKey(str(a["role_id"]))]
		var actions, not []string
		for _, perm := range r.Properties.Permissions {
			actions = append(actions, perm.Actions...)
			not = append(not, perm.NotActions...)
		}
		scope := str(a["scope"])
		p.Grants = append(p.Grants, Grant{Role: r.Properties.RoleName, Scope: scope, Writes: writes(actions, not, scope), Actions: orEmpty(actions)})
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := byID[id]
		sort.Slice(p.Grants, func(i, j int) bool {
			return p.Grants[i].Scope+p.Grants[i].Role < p.Grants[j].Scope+p.Grants[j].Role
		})
		title := p.Identity
		if title == "" {
			title = id
		}
		h := e.Subject("principal", "azure/"+strings.ToLower(id), title)
		if err := h.Set("principal", map[string]any{"system": "azure"}); err != nil {
			return 0, err
		}
		if err := h.Set("cloud_access", p); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// writes are the actions that change something at scope: not a read, not
// excluded by a notAction, and of a provider that can act there.
func writes(actions, not []string, scope string) []string {
	provider := ""
	if i := strings.LastIndex(strings.ToLower(scope), "/providers/"); i >= 0 && !strings.HasPrefix(strings.ToLower(scope), "/providers/") {
		rest := scope[i+len("/providers/"):]
		provider = strings.ToLower(strings.SplitN(rest, "/", 2)[0])
	}
	excluded := map[string]bool{}
	for _, n := range not {
		excluded[strings.ToLower(n)] = true
	}
	out := []string{}
	for _, a := range actions {
		l := strings.ToLower(a)
		if strings.HasSuffix(l, "/read") || excluded[l] {
			continue
		}
		head := strings.SplitN(l, "/", 2)[0]
		if provider != "" && head != "*" && head != provider {
			continue
		}
		out = append(out, a)
	}
	return out
}

// roleKey is a role definition's own id, the same at every scope it is
// named from.
func roleKey(id string) string {
	parts := strings.Split(strings.ToLower(id), "/")
	return parts[len(parts)-1]
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
