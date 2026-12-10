// Package azuredefender reads Microsoft Defender for Cloud as a source that
// brings its own rules. Defender judges its resources; trellis does not
// judge them again. Each assessment (a Defender recommendation) is a rule,
// each resource's assessments are its verdicts, and the exemption behind
// an exempt one is a waiver, weighed by the estate's policy like any other.
//
// Assessments come from Resource Graph's securityresources table. Defender
// exempts through Azure Policy, so an exemption is found the way the
// azure_policy source finds one: from the exempt policy states and the
// policy exemptions, both in Resource Graph. The pod's workload identity
// needs only Reader where it reads.
package azuredefender

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/obs"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources"
	"github.com/orchard-suite/trellis/internal/sources/azurepolicy"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// assessmentsQuery reads every assessment, projecting only what Shape
// reads. A resource outside Azure, read through a connector, names itself
// under another key of resourceDetails, and its source says where it is.
// Each says whether Resource Graph still lists its resource, since an
// assessment can outlive the resource it judges.
var assessmentsQuery = `securityresources
| where type =~ 'microsoft.security/assessments'
| project id = tolower(id), name = tolower(name),
  resource = tolower(coalesce(tostring(properties.resourceDetails.Id), tostring(properties.resourceDetails.ResourceId), tostring(properties.resourceDetails.id))),
  source = coalesce(tostring(properties.resourceDetails.Source), tostring(properties.resourceDetails.source)),
  code = tostring(properties.status.code), cause = tostring(properties.status.cause),
  description = tostring(properties.status.description),
  title = tostring(properties.displayName), severity = tostring(properties.metadata.severity),
  remediation = tostring(properties.metadata.remediationDescription),
  categories = properties.metadata.categories,
  policy = tolower(tostring(properties.metadata.policyDefinitionId))` + azure.Gone("resource", "gone")

// exemptStatesQuery reads the policy states Azure Policy exempts, which
// name the assignment and member behind an exempt assessment.
const exemptStatesQuery = azurepolicy.StatesQuery + "\n| where state == 'Exempt'"

// defaults are what an unset setting means.
var defaults = passthrough.Defaults{
	Pack: "azure-defender", Title: "Defender for Cloud", Family: "security", Fact: "azure_defender",
	Pillar: "platform/security", Engine: "Defender for Cloud", Prefix: "defender",
	About: "Defender for Cloud's recommendations and exemptions, passed through",
}

// Config is the source's settings.
type Config struct {
	Endpoint           string `yaml:"endpoint"`
	azure.Scope        `yaml:",inline"`
	passthrough.Config `yaml:",inline"`
	// Exemptions name the metadata keys of an exemption that hold its owner
	// and, for a mitigated one, its control. Azure has no fields for them.
	Exemptions struct {
		Owner   string `yaml:"owner"`
		Control string `yaml:"control"`
	} `yaml:"exemptions"`
}

// Settings are the source's settings, checked.
type Settings struct {
	passthrough.Settings
	// Owner and Control are the exemption metadata keys.
	Owner, Control string
}

// Settings checks the config and fills its defaults.
func (c Config) Settings(source string) (Settings, error) {
	if err := c.Scope.Check(); err != nil {
		return Settings{}, err
	}
	s, err := c.Config.Settings(source, defaults)
	return Settings{Settings: s, Owner: c.Exemptions.Owner, Control: c.Exemptions.Control}, err
}

// Source reads Defender for Cloud.
type Source struct {
	api      *azure.Management
	scope    azure.Scope
	settings Settings
	log      *slog.Logger

	mu    sync.Mutex
	packs []*pack.Pack
}

// New makes the source.
func New(api *azure.Management, scope azure.Scope, settings Settings, log *slog.Logger) *Source {
	return &Source{api: api, scope: scope, settings: settings, log: log}
}

func init() {
	sources.Register("azure_defender", func(node *yaml.Node, env sources.Env) (sources.Source, error) {
		var c Config
		if err := sources.Decode(node, &c); err != nil {
			return nil, err
		}
		s, err := c.Settings(env.Name)
		if err != nil {
			return nil, fmt.Errorf("azure_defender: %w", err)
		}
		id, err := azure.IdentityFromEnv()
		if err != nil {
			return nil, err
		}
		api := azure.NewManagement(c.Endpoint, func(ctx context.Context) (string, error) { return azure.SignIn(ctx, id, azure.ManagementScope) }, obs.Client(60*time.Second))
		return New(api, c.Scope, s, env.Log), nil
	})
}

// Facts are the facts it writes.
func (s *Source) Facts() []string { return []string{s.settings.Fact} }

// Packs are the pack its last full read made, none when Defender holds no
// assessment.
func (s *Source) Packs() []*pack.Pack {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packs
}

// Collect reads Defender, writes each resource's verdicts and the waivers
// its exemptions make, and keeps the pack for the board. A read that fails
// fails the pass, and the board carries what the last one read.
func (s *Source) Collect(ctx context.Context, w *estate.Writer) error {
	var r Read
	if err := s.query(ctx, assessmentsQuery, &r.Assessments); err != nil {
		return fmt.Errorf("defender assessments: %w", err)
	}
	for _, a := range r.Assessments {
		if a.Exempt() {
			if err := s.query(ctx, exemptStatesQuery, &r.States); err != nil {
				return fmt.Errorf("exempt policy states: %w", err)
			}
			if err := s.query(ctx, azurepolicy.ExemptionsQuery, &r.Exemptions); err != nil {
				return fmt.Errorf("policy exemptions: %w", err)
			}
			break
		}
	}
	shaped, err := Shape(r, s.settings)
	if err != nil {
		return err
	}
	for _, why := range shaped.Skipped {
		s.log.WarnContext(ctx, "defender for cloud left out", "why", why)
	}
	n := passthrough.Write(w, s.settings.Settings, shaped.Verdicts, shaped.Waivers)
	s.mu.Lock()
	s.packs = nil
	if shaped.Pack != nil {
		s.packs = []*pack.Pack{shaped.Pack}
	}
	s.mu.Unlock()
	s.log.InfoContext(ctx, "defender for cloud read", "assessments", len(r.Assessments), "on_deleted_resources", shaped.Gone, "exempt_states", len(r.States), "exemptions", len(r.Exemptions), "resources", n, "waivers", len(shaped.Waivers))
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
