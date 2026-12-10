// Package azureadvisor reads Azure Advisor as a source that brings its own
// rules. Advisor judges its resources; trellis does not judge them again.
// Each recommendation type is a rule, each resource's recommendations are
// its verdicts, and a postponed or dismissed recommendation is a waiver,
// weighed by the estate's policy like any other. Everything comes from
// Resource Graph's advisorresources table, so the pod's workload identity
// needs only Reader where it reads.
package azureadvisor

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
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

// The queries a pass runs. Each projects only what Shape reads; a
// recommendation says whether its resource is gone, since Advisor keeps
// recommendations on a resource after it is deleted.
const (
	recommendationsQuery = `advisorresources
| where type =~ 'microsoft.advisor/recommendations'
| where tostring(properties.category) in~ (%s)
| project id = tolower(id), name = tolower(name),
  recommendation = tolower(tostring(properties.recommendationTypeId)),
  resource = tolower(tostring(properties.resourceMetadata.resourceId)),
  category = tostring(properties.category), impact = tostring(properties.impact),
  problem = tostring(properties.shortDescription.problem),
  solution = tostring(properties.shortDescription.solution),
  status = tostring(properties.recommendationStatus),
  completion = tostring(properties.completionType),
  updated = tostring(properties.lastUpdated)`
	suppressionsQuery = `advisorresources
| where type =~ 'microsoft.advisor/suppressions'
| project id = tolower(id), ttl = tostring(properties.ttl),
  expires = tostring(properties.expirationTimeStamp)`
)

// Categories are Advisor's categories the source reads unless the
// settings name others. Security is left out: Defender for Cloud is the
// engine of security recommendations, and the azure_defender source
// passes it through, so no property is judged twice.
var Categories = []string{"Cost", "HighAvailability", "OperationalExcellence", "Performance"}

// Pillars are the platform pillar of each Advisor category.
var Pillars = map[string]string{
	"Cost":                  "platform/cost",
	"Security":              "platform/security",
	"HighAvailability":      "platform/operations",
	"OperationalExcellence": "platform/operations",
	"Performance":           "platform/operations",
}

// frameworks are each Advisor category's pillar of the Azure
// Well-Architected Framework, carried on its rules as a control.
var frameworks = map[string]string{
	"Cost":                  "waf:CostOptimization",
	"Security":              "waf:Security",
	"HighAvailability":      "waf:Reliability",
	"OperationalExcellence": "waf:OperationalExcellence",
	"Performance":           "waf:PerformanceEfficiency",
}

// defaults are what an unset setting means.
var defaults = passthrough.Defaults{
	Pack: "azure-advisor", Title: "Azure Advisor", Family: "platform", Fact: "azure_advisor",
	Pillar: "platform/operations", Pillars: Pillars, Engine: "Azure Advisor", Prefix: "advisor",
	About: "Azure Advisor's recommendations and postponements, passed through",
}

// Config is the source's settings.
type Config struct {
	Endpoint           string `yaml:"endpoint"`
	azure.Scope        `yaml:",inline"`
	passthrough.Config `yaml:",inline"`
	// Categories are the Advisor categories read; Categories unless set.
	Categories []string `yaml:"categories"`
}

var categoryRE = regexp.MustCompile(`^[A-Za-z]+$`)

// Settings checks the config and fills its defaults.
func (c Config) Settings(source string) (passthrough.Settings, []string, error) {
	if err := c.Scope.Check(); err != nil {
		return passthrough.Settings{}, nil, err
	}
	s, err := c.Config.Settings(source, defaults)
	if err != nil {
		return s, nil, err
	}
	cats := c.Categories
	if len(cats) == 0 {
		cats = Categories
	}
	for _, cat := range cats {
		if !categoryRE.MatchString(cat) {
			return s, nil, fmt.Errorf("category %q is not an Advisor category such as Cost", cat)
		}
	}
	return s, cats, nil
}

// Source reads Azure Advisor.
type Source struct {
	api        *azure.Management
	scope      azure.Scope
	settings   passthrough.Settings
	categories []string
	log        *slog.Logger

	mu    sync.Mutex
	packs []*pack.Pack
}

// New makes the source.
func New(api *azure.Management, scope azure.Scope, settings passthrough.Settings, categories []string, log *slog.Logger) *Source {
	return &Source{api: api, scope: scope, settings: settings, categories: categories, log: log}
}

func init() {
	sources.Register("azure_advisor", func(node *yaml.Node, env sources.Env) (sources.Source, error) {
		var c Config
		if err := sources.Decode(node, &c); err != nil {
			return nil, err
		}
		s, cats, err := c.Settings(env.Name)
		if err != nil {
			return nil, fmt.Errorf("azure_advisor: %w", err)
		}
		id, err := azure.IdentityFromEnv()
		if err != nil {
			return nil, err
		}
		api := azure.NewManagement(c.Endpoint, func(ctx context.Context) (string, error) { return azure.SignIn(ctx, id, azure.ManagementScope) }, obs.Client(60*time.Second))
		return New(api, c.Scope, s, cats, env.Log), nil
	})
}

// Facts are the facts it writes.
func (s *Source) Facts() []string { return []string{s.settings.Fact} }

// Packs are the pack its last full read made, none when Advisor holds no
// recommendation.
func (s *Source) Packs() []*pack.Pack {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packs
}

// Collect reads Advisor, writes each resource's verdicts and the waivers
// its postponements make, and keeps the pack for the board. A read that
// fails fails the pass, and the board carries what the last one read.
func (s *Source) Collect(ctx context.Context, w *estate.Writer) error {
	var r Read
	quoted := make([]string, len(s.categories))
	for i, c := range s.categories {
		quoted[i] = "'" + c + "'"
	}
	if err := s.query(ctx, fmt.Sprintf(recommendationsQuery, strings.Join(quoted, ", "))+azure.Gone("resource", "gone"), &r.Recommendations); err != nil {
		return fmt.Errorf("advisor recommendations: %w", err)
	}
	if err := s.query(ctx, suppressionsQuery, &r.Suppressions); err != nil {
		return fmt.Errorf("advisor suppressions: %w", err)
	}
	shaped, err := Shape(r, s.settings)
	if err != nil {
		return err
	}
	for _, why := range shaped.Skipped {
		s.log.WarnContext(ctx, "azure advisor left out", "why", why)
	}
	n := passthrough.Write(w, s.settings, shaped.Verdicts, shaped.Waivers)
	s.mu.Lock()
	s.packs = nil
	if shaped.Pack != nil {
		s.packs = []*pack.Pack{shaped.Pack}
	}
	s.mu.Unlock()
	rules := 0
	if shaped.Pack != nil {
		rules = len(shaped.Pack.Rules)
	}
	s.log.InfoContext(ctx, "azure advisor read", "recommendations", len(r.Recommendations), "on_deleted_resources", shaped.Gone, "suppressions", len(r.Suppressions), "rules", rules, "resources", n, "waivers", len(shaped.Waivers))
	return nil
}

// query runs one Resource Graph query into out, keyed by id.
func (s *Source) query(ctx context.Context, q string, out any) error {
	rows, err := s.api.Query(ctx, s.scope, q, "id")
	if err != nil {
		return err
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
