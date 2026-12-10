// Package passthrough makes another engine's verdicts into a pack a source
// brings. An engine such as Azure Advisor or Defender for Cloud judges its
// resources with rules of its own; trellis does not judge them again. A
// source reads the engine, says what each of its rules is and what it found
// on each resource, and this package turns that into one rule per engine
// rule whose check reads the engine's verdict and nothing else, a fact per
// resource, and the estate's severity, tier, and pillar for each rule.
package passthrough

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/pack"
)

// Level is a rule's severity and tier, either of which may be unset.
type Level struct {
	Severity estate.Severity `yaml:"severity"`
	Tier     string          `yaml:"tier"`
}

// Tuning is the estate's severity and tier for an engine's rules. A rule
// starts at the engine's own grade (High, Medium, or Low) as a severity,
// or the default's when the engine gives none, and takes the default's
// tier; then levels (by the engine's grade), categories (by the engine's
// category), and rules (by the engine's own id for the rule) lay over it,
// in that order.
type Tuning struct {
	Default    Level            `yaml:"default"`
	Levels     map[string]Level `yaml:"levels"`
	Categories map[string]Level `yaml:"categories"`
	Rules      map[string]Level `yaml:"rules"`
}

// Config is the settings every pass-through source shares, inline in its
// own.
type Config struct {
	// Kind is the kind of subject a resource is, the one the catalog's
	// resources are mapped as, so a finding links to its entity.
	Kind string `yaml:"kind"`
	// Fact is the fact each resource's verdicts are written as.
	Fact string `yaml:"fact"`
	// Pack, Title, and Family are the pack's.
	Pack   string `yaml:"pack"`
	Title  string `yaml:"title"`
	Family string `yaml:"family"`
	// Standard is what every rule enforces; Pillar the pillar a rule
	// serves when Pillars names none for its category.
	Standard string            `yaml:"standard"`
	Pillar   string            `yaml:"pillar"`
	Pillars  map[string]string `yaml:"pillars"`
	Tiers    []string          `yaml:"tiers"`
	Tuning   Tuning            `yaml:"tuning"`
}

// Defaults are a source's own: what an unset setting means, and how the
// engine is named in what a person reads.
type Defaults struct {
	Pack, Title, Family, Fact, Pillar string
	// Pillars are the source's pillar for each engine category; an
	// estate's pillars lay over them.
	Pillars map[string]string
	// Engine names the engine in details, such as Azure Advisor.
	Engine string
	// About says what the pack is.
	About string
	// Prefix starts every rule id, such as advisor.
	Prefix string
}

// Settings say how an engine's rules become a pack. Every name is the
// estate's.
type Settings struct {
	Source                     string
	Pack, Title, Family, About string
	Kind, Fact                 string
	Standard, Pillar           string
	Pillars                    map[string]string
	Tiers                      []string
	Tuning                     Tuning
	Engine, Prefix             string
}

// DefaultStandard is the platform standard rule an engine's verdicts
// enforce unless the estate names another: a baseline binds by default,
// and a deviation needs a written exception.
const DefaultStandard = "baseline-policies-bind-by-default-a-deviation-needs-a-writte"

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Settings checks the config and fills its defaults.
func (c Config) Settings(source string, d Defaults) (Settings, error) {
	or := func(v, d string) string {
		if v == "" {
			return d
		}
		return v
	}
	pillars := map[string]string{}
	for k, v := range d.Pillars {
		pillars[k] = v
	}
	for k, v := range c.Pillars {
		pillars[k] = v
	}
	s := Settings{
		Source: source, Pack: or(c.Pack, d.Pack), Title: or(c.Title, d.Title), Family: or(c.Family, d.Family), About: d.About,
		Kind: or(c.Kind, "azure_resource"), Fact: or(c.Fact, d.Fact),
		Standard: or(c.Standard, DefaultStandard), Pillar: or(c.Pillar, d.Pillar), Pillars: pillars,
		Tiers: c.Tiers, Tuning: c.Tuning, Engine: d.Engine, Prefix: d.Prefix,
	}
	if s.Tuning.Default.Severity == "" {
		s.Tuning.Default.Severity = estate.Medium
	}
	if !nameRE.MatchString(s.Kind) || !nameRE.MatchString(s.Fact) {
		return s, fmt.Errorf("kind %q and fact %q must be lowercase names", s.Kind, s.Fact)
	}
	if len(s.Tiers) > 0 && s.Tuning.Default.Tier == "" {
		return s, fmt.Errorf("the pack has tiers %v, so tuning.default names the tier every rule takes unless another says", s.Tiers)
	}
	levels := map[string]Level{"default": s.Tuning.Default}
	for at, m := range map[string]map[string]Level{"level": s.Tuning.Levels, "category": s.Tuning.Categories, "rule": s.Tuning.Rules} {
		for k, l := range m {
			levels[at+" "+k] = l
		}
	}
	for at, l := range levels {
		if l.Severity != "" && !l.Severity.Valid() {
			return s, fmt.Errorf("tuning %s: severity %q is not critical, high, medium, or low", at, l.Severity)
		}
		if l.Tier != "" && !contains(s.Tiers, l.Tier) {
			return s, fmt.Errorf("tuning %s: tier %q is not one of the tiers %v", at, l.Tier, s.Tiers)
		}
	}
	return s, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Rule is one of the engine's rules, as a source read it.
type Rule struct {
	// ID is the engine's own id for the rule, such as a recommendation
	// type; the rule's id is the source's prefix and it.
	ID string
	// Title says what is wrong, and Fix what to do.
	Title, Fix string
	// Category is the engine's category, which picks the pillar and
	// tuning; Grade the engine's own severity or impact.
	Category, Grade string
	// Controls are the frameworks' controls the rule covers.
	Controls []string
	// Query is the Resource Graph query that shows the engine's verdict on
	// one resource, with {subject} where its key goes.
	Query string
	// Version is anything else that, changed, changes the rule.
	Version string
}

// RuleID is the rule id of an engine rule: the prefix, a dot, and the
// engine's id, lower case, with anything a rule id does not take as "-".
func RuleID(prefix, id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(id) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return prefix + "." + strings.Trim(b.String(), "-")
}

// The states a verdict takes.
const (
	Pass    = "pass"
	Fail    = "fail"
	Unknown = "unknown"
)

// Verdict is the engine's verdict of one rule on one resource.
type Verdict struct {
	// State is pass, fail, or unknown: the engine could not judge it.
	State string `json:"state"`
	// Azure is the engine's own word for it, such as Unhealthy.
	Azure string `json:"azure"`
	// Detail says what the engine found, in words a person reads.
	Detail string `json:"detail"`
}

// rank orders states, worst first.
func rank(state string) int {
	switch state {
	case Fail:
		return 0
	case Unknown:
		return 1
	}
	return 2
}

// Worse is the worse of two verdicts, the first on a tie.
func Worse(a, b Verdict) Verdict {
	if rank(b.State) < rank(a.State) {
		return b
	}
	return a
}

// Verdicts are each resource's verdicts by rule id, the resource by its
// lower-case id.
type Verdicts map[string]map[string]Verdict

// Put keeps the worse of v and what the resource already has for rule.
func (vs Verdicts) Put(resource, rule string, v Verdict) {
	if vs[resource] == nil {
		vs[resource] = map[string]Verdict{}
	}
	if old, ok := vs[resource][rule]; ok {
		v = Worse(old, v)
	}
	vs[resource][rule] = v
}

// Build makes the engine's rules into a pack, and says which rule id each
// engine id became. Two engine ids that make one rule id keep the first,
// in the order of their ids, and the other is named in skipped. A pack
// with no rule is nil: the engine judged nothing.
func (s Settings) Build(rules []Rule) (p *pack.Pack, ids map[string]string, skipped []string, err error) {
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	ids = map[string]string{}
	taken := map[string]string{}
	p = &pack.Pack{
		ID: s.Pack, Title: s.Title, Family: s.Family, Tiers: s.Tiers,
		About: s.About, Source: "source " + s.Source,
	}
	digest := sha256.New()
	for _, r := range rules {
		id := RuleID(s.Prefix, r.ID)
		if other, dup := taken[id]; dup {
			if other != r.ID {
				skipped = append(skipped, fmt.Sprintf("%s rule %s makes rule %s, which %s already has", s.Engine, r.ID, id, other))
			}
			continue
		}
		taken[id] = r.ID
		ids[r.ID] = id
		rl := s.rule(id, r)
		p.Rules = append(p.Rules, rl)
		fmt.Fprintf(digest, "%s|%s|%s|%s|%s|%s|%v|%s|%s\n", rl.ID, rl.Title, rl.Severity, rl.Tier, rl.Pillar, r.Version, rl.Controls, rl.Fix, r.Query)
	}
	if len(p.Rules) == 0 {
		return nil, ids, skipped, nil
	}
	p.Version = hex.EncodeToString(digest.Sum(nil))[:12]
	if err := p.Compile(); err != nil {
		return nil, nil, nil, err
	}
	return p, ids, skipped, nil
}

// Level is the severity and tier the estate gives one engine rule.
func (s Settings) Level(r Rule) Level {
	lvl := s.Tuning.Default
	if g := estate.Severity(strings.ToLower(r.Grade)); g.Valid() {
		lvl.Severity = g
	}
	for _, over := range []Level{s.Tuning.Levels[r.Grade], s.Tuning.Categories[r.Category], s.Tuning.Rules[r.ID]} {
		if over.Severity != "" {
			lvl.Severity = over.Severity
		}
		if over.Tier != "" {
			lvl.Tier = over.Tier
		}
	}
	if len(s.Tiers) == 0 {
		lvl.Tier = ""
	}
	return lvl
}

// rule makes one engine rule a rule whose check reads the engine's verdict
// and nothing else.
func (s Settings) rule(id string, r Rule) *pack.Rule {
	lvl := s.Level(r)
	pillar := s.Pillar
	if p := s.Pillars[r.Category]; p != "" {
		pillar = p
	}
	title := strings.TrimSpace(r.Title)
	if title == "" {
		title = r.ID
	}
	fix := strings.TrimSpace(r.Fix)
	if fix == "" {
		fix = "Do what " + s.Engine + " recommends."
	}
	controls := append([]string(nil), r.Controls...)
	sort.Strings(controls)
	v := s.Fact + "[" + strconv.Quote(id) + "]"
	evidence := fmt.Sprintf(`[{"source": "Azure Resource Graph", "got": %s.azure}]`, v)
	if r.Query != "" {
		before, after, _ := strings.Cut(r.Query, "{subject}")
		evidence = fmt.Sprintf(`[{"source": "Azure Resource Graph", "query": %s + subject.key + %s, "got": %s.azure}]`, strconv.Quote(before), strconv.Quote(after), v)
	}
	return &pack.Rule{
		ID: id, Title: title, Kind: s.Kind, Severity: lvl.Severity, Tier: lvl.Tier,
		Standard: s.Standard, Pillar: pillar, Controls: controls,
		Stages: []pack.Stage{pack.Board},
		Needs:  map[string]string{s.Fact: s.Engine + " was not read for it"},
		Skip:   []*pack.Condition{{If: "!(" + strconv.Quote(id) + " in " + s.Fact + ")", Because: s.Engine + " does not judge it"}},
		Unknown: []*pack.Condition{{
			If:      fmt.Sprintf("%s.state == %q", v, Unknown),
			Explain: v + ".detail",
		}},
		Check:    fmt.Sprintf("%s.state == %q", v, Pass),
		Detail:   v + ".detail",
		Evidence: evidence,
		Fix:      fix,
	}
}

// Write puts the verdicts on the estate: each resource's as one fact on
// the subject of the settings' kind, and an empty one on every other
// subject of that kind a source before it brought, which the engine does
// not judge, so the rules do not apply to it rather than lacking data. It
// adds the waivers and says how many resources the engine judged.
func Write(w *estate.Writer, s Settings, verdicts Verdicts, waivers []estate.Waiver) int {
	keys := make([]string, 0, len(verdicts))
	for k := range verdicts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		_ = w.Subject(s.Kind, key, key[strings.LastIndex(key, "/")+1:]).Set(s.Fact, verdicts[key])
	}
	for _, sub := range w.Of(s.Kind) {
		if _, judged := verdicts[sub.Key]; !judged {
			_ = w.Subject(s.Kind, sub.Key, sub.Title).Set(s.Fact, map[string]Verdict{})
		}
	}
	w.AddWaivers(waivers)
	return len(keys)
}
