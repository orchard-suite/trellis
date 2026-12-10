// Package aprl reads the Azure Proactive Resiliency Library v2 as a source
// that brings its own rules. The library is Microsoft's: resiliency
// recommendations per Azure resource type, each with a Resource Graph query
// that returns the resources that do not meet it. The library judges;
// trellis does not judge again. Each recommendation is a rule, each
// resource its query returns fails it, and each other resource of its type
// passes it.
//
// The source carries the library at one commit (library.json), fetched
// and checked by make aprl, so an upgrade is a new commit and a release,
// never a read of the library's moving branch. Recommendations Advisor
// already judges are left to the azure_advisor source. The pod's workload
// identity needs only Reader where it reads.
package aprl

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/obs"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// Pillars are the platform pillar of each of the library's categories
// that is not resiliency, which every other serves.
var Pillars = map[string]string{
	"Security": "platform/security",
}

// defaults are what an unset setting means.
var defaults = passthrough.Defaults{
	Pack: "azure-aprl", Title: "Azure Proactive Resiliency Library", Family: "platform", Fact: "azure_aprl",
	Pillar: "platform/operations", Pillars: Pillars, Engine: "The Azure Proactive Resiliency Library", Prefix: "aprl",
	About: "The Azure Proactive Resiliency Library's recommendations, passed through",
}

// Config is the source's settings.
type Config struct {
	Endpoint           string `yaml:"endpoint"`
	azure.Scope        `yaml:",inline"`
	passthrough.Config `yaml:",inline"`
}

// Settings checks the config and fills its defaults.
func (c Config) Settings(source string) (passthrough.Settings, error) {
	if err := c.Scope.Check(); err != nil {
		return passthrough.Settings{}, err
	}
	return c.Config.Settings(source, defaults)
}

// Source runs the library's queries.
type Source struct {
	api      *azure.Management
	scope    azure.Scope
	settings passthrough.Settings
	lib      Library
	log      *slog.Logger

	mu    sync.Mutex
	packs []*pack.Pack
}

// New makes the source over a library.
func New(api *azure.Management, scope azure.Scope, settings passthrough.Settings, lib Library, log *slog.Logger) *Source {
	return &Source{api: api, scope: scope, settings: settings, lib: lib, log: log}
}

func init() {
	sources.Register("azure_aprl", func(node *yaml.Node, env sources.Env) (sources.Source, error) {
		var c Config
		if err := sources.Decode(node, &c); err != nil {
			return nil, err
		}
		s, err := c.Settings(env.Name)
		if err != nil {
			return nil, fmt.Errorf("azure_aprl: %w", err)
		}
		lib, err := Carried()
		if err != nil {
			return nil, err
		}
		id, err := azure.IdentityFromEnv()
		if err != nil {
			return nil, err
		}
		api := azure.NewManagement(c.Endpoint, func(ctx context.Context) (string, error) { return azure.SignIn(ctx, id, azure.ManagementScope) }, obs.Client(60*time.Second))
		return New(api, c.Scope, s, lib, env.Log), nil
	})
}

// Facts are the facts it writes.
func (s *Source) Facts() []string { return []string{s.settings.Fact} }

// Packs are the pack its last full read made, none when the estate holds
// no resource the library has a recommendation for.
func (s *Source) Packs() []*pack.Pack {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packs
}

// aliases are the library's resource types that Resource Graph lists
// under another name.
var aliases = map[string]string{
	"microsoft.subscription/subscriptions": "microsoft.resources/subscriptions",
}

// listed is the type a resource of the library's type is listed as.
func listed(typ string) string {
	if a, ok := aliases[typ]; ok {
		return a
	}
	return typ
}

// inventoryQuery lists every resource of the types named.
const inventoryQuery = `resources
| union resourcecontainers
| where type in~ (%s)
| project id = tolower(id), type = tolower(type)`

// Wrap makes a library query one Resource Graph pages whole: one row per
// resource it returns, keyed by the resource's lower-case id, with what
// the query says of it.
func Wrap(query string) string {
	return query + `
| extend trellisResource = tolower(tostring(id)), trellisParams = strcat_delim('; ', column_ifexists('param1', ''), column_ifexists('param2', ''), column_ifexists('param3', ''), column_ifexists('param4', ''), column_ifexists('param5', ''))
| summarize trellisParams = make_set(trellisParams, 20) by trellisResource`
}

// Collect lists the estate's resources of the library's types, runs each
// recommendation's query over a type the estate has, writes each
// resource's verdicts, and keeps the pack for the board. A query that
// fails leaves its rule without data on its type's resources; when every
// one fails, the read fails and the board carries the last.
func (s *Source) Collect(ctx context.Context, w *estate.Writer) error {
	types := map[string]bool{}
	for _, r := range s.lib.Recommendations {
		types[listed(r.Type)] = true
	}
	names := make([]string, 0, len(types))
	for t := range types {
		names = append(names, "'"+strings.ReplaceAll(t, "'", "")+"'")
	}
	sort.Strings(names)
	rows, err := s.api.Query(ctx, s.scope, fmt.Sprintf(inventoryQuery, strings.Join(names, ", ")), "id")
	if err != nil {
		return fmt.Errorf("aprl inventory: %w", err)
	}
	read := Read{Resources: map[string][]string{}, Found: map[string][]Row{}, Failed: map[string]string{}}
	for _, row := range rows {
		id, _ := row["id"].(string)
		typ, _ := row["type"].(string)
		read.Resources[typ] = append(read.Resources[typ], id)
	}
	ran := 0
	for _, r := range s.lib.Recommendations {
		if len(read.Resources[listed(r.Type)]) == 0 {
			continue
		}
		ran++
		found, err := s.api.Query(ctx, s.scope, Wrap(r.Query), "trellisResource")
		if err != nil {
			read.Failed[r.GUID] = err.Error()
			s.log.WarnContext(ctx, "aprl query failed", "recommendation", r.GUID, "error", err.Error())
			continue
		}
		for _, row := range found {
			resource, _ := row["trellisResource"].(string)
			var params []string
			list, _ := row["trellisParams"].([]any)
			for _, p := range list {
				if text, ok := p.(string); ok {
					params = append(params, text)
				}
			}
			read.Found[r.GUID] = append(read.Found[r.GUID], Row{Resource: resource, Params: params})
		}
	}
	if ran > 0 && len(read.Failed) == ran {
		return fmt.Errorf("every aprl query failed, such as: %s", firstFailure(read.Failed))
	}
	shaped, err := Shape(s.lib, read, s.settings)
	if err != nil {
		return err
	}
	for _, why := range shaped.Skipped {
		s.log.WarnContext(ctx, "aprl left out", "why", why)
	}
	n := passthrough.Write(w, s.settings, shaped.Verdicts, nil)
	s.mu.Lock()
	s.packs = nil
	if shaped.Pack != nil {
		s.packs = []*pack.Pack{shaped.Pack}
	}
	s.mu.Unlock()
	s.log.InfoContext(ctx, "aprl read", "commit", s.lib.Commit, "resources", len(rows), "queries", ran, "failed", len(read.Failed), "judged", n)
	return nil
}

func firstFailure(failed map[string]string) string {
	keys := make([]string, 0, len(failed))
	for k := range failed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0] + ": " + failed[keys[0]]
}
