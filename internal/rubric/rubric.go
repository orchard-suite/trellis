// Package rubric reads rubrics and scores them (ORC-4027). A rubric is a
// weighted reading of the verdicts the judge already gave: categories of
// criteria, each worth points, each with a measure over the pass's
// verdicts, bands that turn the measure into met, partial, or missing, one
// action that meets it, and its effort; or, as an aggregate (ORC-4028),
// other rubrics as its parts, each worth a weight. It is data in a file, beside the packs, and an
// edition pins it by version and hash as it pins a pack. A score is a pure
// function of the pass, the rubric, and the exceptions the judge applied:
// the same inputs give the same bytes. Nothing here judges a fact again.
package rubric

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Better is which way a rubric's total reads: higher, where met criteria
// earn points, or lower, where unmet ones count against.
type Better string

const (
	Higher Better = "higher"
	Lower  Better = "lower"
)

// Effort is how much one action takes: small, medium, or large.
type Effort string

const (
	Small  Effort = "S"
	Medium Effort = "M"
	Large  Effort = "L"
)

func (e Effort) rank() int {
	switch e {
	case Small:
		return 0
	case Medium:
		return 1
	}
	return 2
}

// Rubric is one rubric file.
type Rubric struct {
	// ID is the rubric's family: every version of it shares the id.
	ID    string `yaml:"rubric" json:"rubric"`
	Title string `yaml:"title" json:"title"`
	About string `yaml:"about" json:"about,omitempty"`
	// Version is a whole number, shown as v1, v2.
	Version int    `yaml:"version" json:"version"`
	Better  Better `yaml:"better" json:"better"`
	// Max is the points the categories' weights add up to.
	Max float64 `yaml:"max" json:"max"`
	// Subject is what the rubric scores, as the catalog names it: its
	// kind and its key, such as an organization.
	Subject Ref `yaml:"subject" json:"subject"`
	// Owner is who answers for the score, as the catalog names it, such
	// as a team; optional.
	Owner *Ref `yaml:"owner" json:"owner,omitempty"`
	// Document is the address of the document people read the rubric in,
	// workspace/document in a Vantage hub, which must carry the same
	// version; optional.
	Document string `yaml:"document" json:"document,omitempty"`
	// Report is a link to the report that reads the score; optional.
	Report string `yaml:"report" json:"report,omitempty"`
	// Unread is how a criterion no source reads counts: counted, the
	// default, earns nothing out of max; excluded leaves it out of both
	// the earned and the read points, so the score is earned over read
	// and the evidence is read over applicable (ORC-4029).
	Unread Unread `yaml:"unread" json:"unread,omitempty"`
	// FlagBelow is the evidence, in percent, under which a category or a
	// part is flagged; 60 when left out.
	FlagBelow *float64 `yaml:"flag_below" json:"flag_below,omitempty"`
	// Provisional marks the score provisional while either of its
	// conditions holds; optional.
	Provisional *ProvisionalRule `yaml:"provisional" json:"provisional,omitempty"`
	Categories  []*Category      `yaml:"categories" json:"categories"`
	// Parts make the rubric an aggregate: it scores other rubrics' scores,
	// each worth its weight, in place of categories of its own. A rubric
	// names categories or parts, never both. Bind gives an aggregate its
	// parts' categories, one per part.
	Parts []*Part `yaml:"parts" json:"parts,omitempty"`
	// Changes is the rubric's change log: one entry per version.
	Changes []Change `yaml:"changes" json:"changes"`

	// Source is the file the rubric came from; Hash is sha256:<hex> over
	// its bytes, as an edition pins it.
	Source string `yaml:"-" json:"source"`
	Hash   string `yaml:"-" json:"hash"`
}

// Unread is how a rubric counts a criterion no source reads.
type Unread string

const (
	// Counted: an unread criterion earns nothing out of max, and an
	// empty one reads unknown. The default, as every rubric scored before
	// ORC-4029.
	Counted Unread = "counted"
	// Excluded: an unread criterion is out of the earned and the read
	// points, and one whose subject set is empty is not applicable, out
	// of the score and the evidence alike.
	Excluded Unread = "excluded"
)

// excludes says whether the rubric leaves unread criteria out.
func (r *Rubric) excludes() bool { return r.Unread == Excluded }

// DefaultFlagBelow is the evidence under which a category or part is
// flagged when the rubric names none.
const DefaultFlagBelow = 60.0

// flagBelow is the evidence under which a category or part is flagged.
func (r *Rubric) flagBelow() float64 {
	if r.FlagBelow != nil {
		return *r.FlagBelow
	}
	return DefaultFlagBelow
}

// ProvisionalRule says when a score is provisional: while its evidence is
// under EvidenceBelow, or while When counts any subject.
type ProvisionalRule struct {
	EvidenceBelow *float64 `yaml:"evidence_below" json:"evidence_below,omitempty"`
	When          *When    `yaml:"when" json:"when,omitempty"`
}

// When is a count of subjects that holds while it is above 0: a saved
// query's number, or the subjects of a kind inside one pack's scope.
type When struct {
	Query    *QueryMeasure `yaml:"query" json:"query,omitempty"`
	Subjects *WhenSubjects `yaml:"subjects" json:"subjects,omitempty"`
}

// WhenSubjects counts the subjects of one kind, inside one pack's scope
// when In names it.
type WhenSubjects struct {
	Kind string     `yaml:"kind" json:"kind"`
	In   *PackScope `yaml:"in" json:"in,omitempty"`
}

// Ref names a thing in the catalog: its kind and its key.
type Ref struct {
	Kind string `yaml:"kind" json:"kind"`
	Key  string `yaml:"key" json:"key"`
}

// Part is one rubric an aggregate scores, worth Weight points: it earns
// Weight times its score over its max, proportionally, never banded. A
// part whose better is lower earns Weight times what it did not lose, so
// the aggregate reads one way whatever way its parts read.
type Part struct {
	Rubric string  `yaml:"rubric" json:"rubric"`
	Weight float64 `yaml:"weight" json:"weight"`
	// About says why the part weighs what it does; optional.
	About string `yaml:"about" json:"about,omitempty"`

	// of is the part's rubric, bound; off says why it is not scored, ""
	// when it is.
	of  *Rubric
	off string
}

// Of is the part's rubric, once Bind has bound it.
func (p *Part) Of() *Rubric { return p.of }

// Scored says whether the rubrics in force score the part.
func (p *Part) Scored() bool { return p.of != nil && p.off == "" }

// Aggregate says whether the rubric scores other rubrics' scores.
func (r *Rubric) Aggregate() bool { return len(r.Parts) > 0 }

// Category is a group of criteria worth Weight points.
type Category struct {
	ID       string       `yaml:"id" json:"id"`
	Title    string       `yaml:"title" json:"title"`
	About    string       `yaml:"about" json:"about,omitempty"`
	Weight   float64      `yaml:"weight" json:"weight"`
	Criteria []*Criterion `yaml:"criteria" json:"criteria"`
}

// Criterion is one control of the rubric: what it asks, why, how it is
// measured, how the measure earns its points, and what meets it.
type Criterion struct {
	ID      string  `yaml:"id" json:"id"`
	Title   string  `yaml:"title" json:"title"`
	Why     string  `yaml:"why" json:"why"`
	Points  float64 `yaml:"points" json:"points"`
	Measure Measure `yaml:"measure" json:"measure"`
	Bands   Bands   `yaml:"bands" json:"bands"`
	// Credit earns the points in proportion, in place of bands: none at
	// or past Floor, all at or past Target, linear between.
	Credit *Credit `yaml:"credit" json:"credit,omitempty"`
	// Action is one sentence that meets the criterion.
	Action string `yaml:"action" json:"action"`
	Effort Effort `yaml:"effort" json:"effort"`
	// Refs are the standard's lines or records it checks, as citations or
	// links.
	Refs []string `yaml:"refs" json:"refs,omitempty"`

	Category string `yaml:"-" json:"-"`
}

// Measure is how a criterion is measured: exactly one of these.
type Measure struct {
	Rules    *RulesMeasure    `yaml:"rules" json:"rules,omitempty"`
	Tier     *TierMeasure     `yaml:"tier" json:"tier,omitempty"`
	Coverage *CoverageMeasure `yaml:"coverage" json:"coverage,omitempty"`
	Query    *QueryMeasure    `yaml:"query" json:"query,omitempty"`
	Subjects *SubjectsMeasure `yaml:"subjects" json:"subjects,omitempty"`
	Value    *ValueMeasure    `yaml:"value" json:"value,omitempty"`
}

// RulesMeasure is the share of subjects that pass every named rule that
// applies to them: of one pack's, optionally only those inside one of its
// scopes, or, with no pack, rules of any packs, the ones sources bring
// included, optionally only the subjects In admits. A subject no named
// rule applies to is outside it.
type RulesMeasure struct {
	Pack  string     `yaml:"pack" json:"pack"`
	Rules []string   `yaml:"rules" json:"rules"`
	Scope string     `yaml:"scope" json:"scope,omitempty"`
	In    *PackScope `yaml:"in" json:"in,omitempty"`
	// Weight weighs each subject by one of its fields; optional.
	Weight *Weight `yaml:"weight" json:"weight,omitempty"`
}

// ValueMeasure grades each subject of one kind on a number a source wrote
// for it, Fact as a dotted path, between the bounds of Credit, and
// averages the grades, weighted by Weight when it is named, in percent. A
// subject with no number earns nothing; one In leaves out is outside it.
type ValueMeasure struct {
	Kind   string     `yaml:"kind" json:"kind"`
	Fact   string     `yaml:"fact" json:"fact"`
	In     *PackScope `yaml:"in" json:"in,omitempty"`
	Credit Credit     `yaml:"credit" json:"credit"`
	Weight *Weight    `yaml:"weight" json:"weight,omitempty"`
}

// Credit is a graded share between two bounds: nothing at or past Floor,
// everything at or past Target, linear between. Floor above Target reads
// lower as better.
type Credit struct {
	Floor  *float64 `yaml:"floor" json:"floor"`
	Target *float64 `yaml:"target" json:"target"`
}

// Share is the share of the credit a value earns, from 0 to 1.
func (c Credit) Share(v float64) float64 {
	f, t := *c.Floor, *c.Target
	s := (v - f) / (t - f)
	return math.Max(0, math.Min(1, s))
}

func (c Credit) validate(bad func(string, ...any), what string) {
	switch {
	case c.Floor == nil || c.Target == nil:
		bad("%s names its floor and its target", what)
	case *c.Floor == *c.Target:
		bad("%s's floor and target are two numbers, not one", what)
	}
}

// Weight weighs each subject of a share by one of its fields, Field as a
// dotted path into its facts: the weight Values gives its value, or
// Default when it has none or one Values does not name. A subject of a
// kind no subject carries the field on weighs 1.
type Weight struct {
	Field   string             `yaml:"field" json:"field"`
	Values  map[string]float64 `yaml:"values" json:"values"`
	Default *float64           `yaml:"default" json:"default,omitempty"`
}

// Of is the weight of a field's value, as text: Values's, or Default's,
// or 1 when there is no default.
func (w *Weight) Of(v string, has bool) float64 {
	if has {
		if n, ok := w.Values[v]; ok {
			return n
		}
	}
	if w.Default != nil {
		return *w.Default
	}
	return 1
}

func (w *Weight) validate(bad func(string, ...any)) {
	if w.Field == "" {
		bad("a weight names the field it weighs by")
	}
	if len(w.Values) == 0 {
		bad("a weight gives at least one value its weight")
	}
	for v, n := range w.Values {
		if n <= 0 {
			bad("a weight's value %s weighs above 0", v)
		}
	}
	if w.Default != nil && *w.Default <= 0 {
		bad("a weight's default weighs above 0")
	}
}

// SubjectsMeasure is the share of the subjects of one kind, optionally
// only those one pack's scope admits, that pass every counted rule of
// every pack that applies to them: the estate's packs and those sources
// bring alike. A subject with any open finding, or any rule that applies
// and had no data, does not pass; a rule out of its scope or skipped does
// not count against it.
type SubjectsMeasure struct {
	Kind string     `yaml:"kind" json:"kind"`
	In   *PackScope `yaml:"in" json:"in,omitempty"`
	// Weight weighs each subject by one of its fields; optional.
	Weight *Weight `yaml:"weight" json:"weight,omitempty"`
}

// PackScope names one scope of one pack, evaluated as the pack evaluates
// it.
type PackScope struct {
	Pack  string `yaml:"pack" json:"pack"`
	Scope string `yaml:"scope" json:"scope"`
}

// TierMeasure is the share of a tiered pack's subjects at or above a tier.
type TierMeasure struct {
	Pack    string `yaml:"pack" json:"pack"`
	AtLeast string `yaml:"at_least" json:"at_least"`
}

// CoverageMeasure is the share of the standard's lines that at least one
// counted rule checks: the edition's (Lines: edition), or a built-in
// set's (its id); only those of one area when Area is set, or exactly
// the lines Refs names, in its order, when it is set. A named line the set
// does not hold is one no rule checks.
type CoverageMeasure struct {
	Lines string   `yaml:"lines" json:"lines"`
	Area  string   `yaml:"area" json:"area,omitempty"`
	Refs  []string `yaml:"refs" json:"refs,omitempty"`
}

// QueryMeasure is a number read from a catalog's saved query: how many
// rows it matched (Value: count), or the first row's value of a column.
type QueryMeasure struct {
	ID    string `yaml:"id" json:"id"`
	Value string `yaml:"value" json:"value"`
}

// Count is the QueryMeasure value that reads how many rows matched.
const Count = "count"

// QueryKind is the kind of subject a catalog source writes a saved query's
// answer as, keyed by the query's id, with the fact QueryFact.
const (
	QueryKind = "saved_query"
	QueryFact = "query"
)

// Bands turn a measure into a state: met earns every point, partial its
// Earns share, and anything else is missing and earns none.
type Bands struct {
	Met     Band  `yaml:"met" json:"met"`
	Partial *Band `yaml:"partial" json:"partial,omitempty"`
}

// Band is a range of the measure, both ends included; an end left out is
// open. Earns is the share of the points a partial band earns.
type Band struct {
	Min   *float64 `yaml:"min" json:"min,omitempty"`
	Max   *float64 `yaml:"max" json:"max,omitempty"`
	Earns float64  `yaml:"earns" json:"earns,omitempty"`
}

func (b Band) holds(v float64) bool {
	return (b.Min == nil || v >= *b.Min) && (b.Max == nil || v <= *b.Max)
}

// Change is one version's entry in the change log: the day it was
// released, what moved, and the record that adopted it.
type Change struct {
	Version int    `yaml:"version" json:"version"`
	Date    string `yaml:"date" json:"date"`
	What    string `yaml:"what" json:"what"`
	Record  string `yaml:"record" json:"record,omitempty"`
}

// Released is the day the change log gives the version in force.
func (r *Rubric) Released() (time.Time, bool) {
	for _, c := range r.Changes {
		if c.Version == r.Version {
			t, err := time.Parse(time.DateOnly, c.Date)
			return t, err == nil
		}
	}
	return time.Time{}, false
}

// Ref names the rubric and its version, as rubric@vN.
func (r *Rubric) Ref() string { return fmt.Sprintf("%s@v%d", r.ID, r.Version) }

// Criteria are every criterion, category by category.
func (r *Rubric) Criteria() []*Criterion {
	var out []*Criterion
	for _, c := range r.Categories {
		out = append(out, c.Criteria...)
	}
	return out
}

// Criterion finds one by id.
func (r *Rubric) Criterion(id string) (*Criterion, bool) {
	for _, c := range r.Criteria() {
		if c.ID == id {
			return c, true
		}
	}
	return nil, false
}

// Digest is a fingerprint of what the criterion asks: its points, its
// measure, and its bands or credit. Two versions of a rubric whose
// criterion of one id has the same digest measure it the same way.
func (c *Criterion) Digest() string {
	b, _ := json.Marshal(struct {
		Points  float64 `json:"points"`
		Measure Measure `json:"measure"`
		Bands   Bands   `json:"bands"`
		Credit  *Credit `json:"credit,omitempty"`
	}{c.Points, c.Measure, c.Bands, c.Credit})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// Hash is how an edition pins a rubric file: sha256:<hex> over its bytes
// as written, as a pack is pinned.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

var (
	idRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	keyRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// Parse reads one rubric file and holds it to the rules a rubric is held
// to.
func Parse(data []byte, source string) (*Rubric, error) {
	var r Rubric
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	r.Source = source
	r.Hash = Hash(data)
	if err := r.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return &r, nil
}

// close says whether two sums of points are the same, to a hundredth.
func same(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func (r *Rubric) validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if !idRE.MatchString(r.ID) {
		bad("rubric %q: an id is lower case: letters, digits, dot, dash, underscore", r.ID)
	}
	if strings.TrimSpace(r.Title) == "" {
		bad("rubric %s has no title", r.ID)
	}
	if r.Version < 1 {
		bad("version is a whole number from 1")
	}
	if r.Better != Higher && r.Better != Lower {
		bad("better is higher or lower, not %q", r.Better)
	}
	if r.Max <= 0 {
		bad("max is the points the rubric is out of, above 0")
	}
	if r.Subject.Kind == "" || r.Subject.Key == "" {
		bad("subject names the kind and the key of what the rubric scores")
	}
	if r.Owner != nil && (r.Owner.Kind == "" || r.Owner.Key == "") {
		bad("owner names a kind and a key, or is left out")
	}
	if r.Document != "" && strings.Count(r.Document, "/") != 1 {
		bad("document is a Vantage document's address, workspace/document, not %q", r.Document)
	}
	switch r.Unread {
	case "", Counted, Excluded:
	default:
		bad("unread is counted or excluded, not %q", r.Unread)
	}
	if r.FlagBelow != nil && (*r.FlagBelow < 0 || *r.FlagBelow > 100) {
		bad("flag_below is an evidence share, from 0 to 100")
	}
	if p := r.Provisional; p != nil {
		if p.EvidenceBelow == nil && p.When == nil {
			bad("provisional names evidence_below, when, or both")
		}
		if p.EvidenceBelow != nil && (*p.EvidenceBelow <= 0 || *p.EvidenceBelow > 100) {
			bad("provisional's evidence_below is an evidence share, above 0 and up to 100")
		}
		if w := p.When; w != nil {
			switch {
			case (w.Query == nil) == (w.Subjects == nil):
				bad("provisional's when is exactly one of query or subjects")
			case w.Query != nil && (w.Query.ID == "" || w.Query.Value == ""):
				bad("provisional's when query names the saved query's id and its value")
			case w.Subjects != nil && w.Subjects.Kind == "":
				bad("provisional's when subjects names the kind it counts")
			case w.Subjects != nil && w.Subjects.In != nil && (w.Subjects.In.Pack == "" || w.Subjects.In.Scope == ""):
				bad("provisional's when subjects' in names a pack and one of its scopes")
			}
		}
	}
	switch {
	case len(r.Categories) > 0 && len(r.Parts) > 0:
		bad("a rubric names categories or parts, never both")
	case len(r.Parts) > 0:
		r.validateParts(bad)
	case len(r.Categories) == 0:
		bad("a rubric has at least one category, or, as an aggregate, at least one part")
	}
	cats, crits := map[string]bool{}, map[string]bool{}
	weights := 0.0
	for _, c := range r.Categories {
		if !keyRE.MatchString(c.ID) {
			bad("category %q: an id is lower case letters, digits, dash, underscore, starting with a letter", c.ID)
		}
		if cats[c.ID] {
			bad("two categories are %s", c.ID)
		}
		cats[c.ID] = true
		if strings.TrimSpace(c.Title) == "" {
			bad("category %s has no title", c.ID)
		}
		if c.Weight <= 0 {
			bad("category %s: its weight is the points it is worth, above 0", c.ID)
		}
		weights += c.Weight
		if len(c.Criteria) == 0 {
			bad("category %s has no criteria", c.ID)
		}
		points := 0.0
		for _, k := range c.Criteria {
			k.Category = c.ID
			if !keyRE.MatchString(k.ID) {
				bad("criterion %q: an id is lower case letters, digits, dash, underscore, starting with a letter", k.ID)
			}
			if crits[k.ID] {
				bad("two criteria are %s: a criterion's id is its name across versions", k.ID)
			}
			crits[k.ID] = true
			if err := k.validate(); err != nil {
				bad("criterion %s: %w", k.ID, err)
			}
			points += k.Points
		}
		if !same(points, c.Weight) {
			bad("category %s weighs %g and its criteria's points add up to %g", c.ID, c.Weight, points)
		}
	}
	if len(r.Categories) > 0 && !same(weights, r.Max) {
		bad("the categories weigh %g and max is %g", weights, r.Max)
	}
	versions := map[int]bool{}
	for _, ch := range r.Changes {
		if ch.Version < 1 || ch.Version > r.Version {
			bad("the change log has version %d, and the rubric is v%d", ch.Version, r.Version)
		}
		if versions[ch.Version] {
			bad("the change log has version %d twice", ch.Version)
		}
		versions[ch.Version] = true
		if _, err := time.Parse(time.DateOnly, ch.Date); err != nil {
			bad("the change log's v%d: date is a day, such as 2026-12-01", ch.Version)
		}
		if strings.TrimSpace(ch.What) == "" {
			bad("the change log's v%d says nothing of what moved", ch.Version)
		}
	}
	for v := 1; v <= r.Version; v++ {
		if !versions[v] {
			bad("the change log has no entry for v%d: it holds one per version", v)
		}
	}
	sort.Slice(r.Changes, func(i, j int) bool { return r.Changes[i].Version > r.Changes[j].Version })
	return errors.Join(errs...)
}

func (r *Rubric) validateParts(bad func(string, ...any)) {
	seen := map[string]bool{}
	weights := 0.0
	for _, p := range r.Parts {
		if !idRE.MatchString(p.Rubric) {
			bad("part %q: a part names a rubric by its id", p.Rubric)
		}
		if p.Rubric == r.ID {
			bad("part %s is the rubric itself", p.Rubric)
		}
		if seen[p.Rubric] {
			bad("two parts are rubric %s", p.Rubric)
		}
		seen[p.Rubric] = true
		if p.Weight <= 0 {
			bad("part %s: its weight is the points it is worth, above 0", p.Rubric)
		}
		weights += p.Weight
	}
	if !same(weights, r.Max) {
		bad("the parts weigh %g and max is %g", weights, r.Max)
	}
}

func (k *Criterion) validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if strings.TrimSpace(k.Title) == "" {
		bad("no title")
	}
	if strings.TrimSpace(k.Why) == "" {
		bad("no why")
	}
	if strings.TrimSpace(k.Action) == "" {
		bad("no action: one sentence that meets it")
	}
	if k.Points <= 0 {
		bad("points are above 0")
	}
	if k.Effort != Small && k.Effort != Medium && k.Effort != Large {
		bad("effort is S, M, or L, not %q", k.Effort)
	}
	m := k.Measure
	n := 0
	if m.Rules != nil {
		n++
		if len(m.Rules.Rules) == 0 {
			bad("a rules measure names at least one rule")
		}
		if m.Rules.Pack == "" && m.Rules.Scope != "" {
			bad("a rules measure's scope is its pack's: with no pack, name a pack's scope with in")
		}
		if m.Rules.Pack != "" && m.Rules.In != nil {
			bad("a rules measure of one pack names its scope with scope, not in")
		}
		if in := m.Rules.In; in != nil && (in.Pack == "" || in.Scope == "") {
			bad("a rules measure's in names a pack and one of its scopes")
		}
		seen := map[string]bool{}
		for _, id := range m.Rules.Rules {
			if seen[id] {
				bad("a rules measure names rule %s twice", id)
			}
			seen[id] = true
		}
		if m.Rules.Weight != nil {
			m.Rules.Weight.validate(bad)
		}
	}
	if m.Tier != nil {
		n++
		if m.Tier.Pack == "" || m.Tier.AtLeast == "" {
			bad("a tier measure names its pack and the tier, at_least")
		}
	}
	if m.Coverage != nil {
		n++
		if m.Coverage.Lines == "" {
			bad("a coverage measure names its lines: edition, or a built-in set's id")
		}
		if m.Coverage.Refs != nil {
			if m.Coverage.Area != "" {
				bad("a coverage measure names its lines by refs or by area, not both")
			}
			if len(m.Coverage.Refs) == 0 {
				bad("a coverage measure's refs name at least one line")
			}
			seen := map[string]bool{}
			for _, ref := range m.Coverage.Refs {
				switch {
				case strings.TrimSpace(ref) == "":
					bad("a coverage measure's refs are never empty")
				case seen[ref]:
					bad("a coverage measure names the line %s twice", ref)
				}
				seen[ref] = true
			}
		}
	}
	if m.Query != nil {
		n++
		if m.Query.ID == "" || m.Query.Value == "" {
			bad("a query measure names the saved query's id and its value: count, or a column")
		}
	}
	if m.Subjects != nil {
		n++
		if m.Subjects.Kind == "" {
			bad("a subjects measure names the kind of subject it reads")
		}
		if in := m.Subjects.In; in != nil && (in.Pack == "" || in.Scope == "") {
			bad("a subjects measure's in names a pack and one of its scopes")
		}
		if m.Subjects.Weight != nil {
			m.Subjects.Weight.validate(bad)
		}
	}
	if m.Value != nil {
		n++
		if m.Value.Kind == "" || m.Value.Fact == "" {
			bad("a value measure names the kind of subject it reads and the fact that holds its number")
		}
		if in := m.Value.In; in != nil && (in.Pack == "" || in.Scope == "") {
			bad("a value measure's in names a pack and one of its scopes")
		}
		m.Value.Credit.validate(bad, "a value measure's credit")
		if m.Value.Weight != nil {
			m.Value.Weight.validate(bad)
		}
	}
	if n != 1 {
		bad("a measure is exactly one of rules, tier, coverage, query, subjects, or value")
	}
	b := k.Bands
	banded := b.Met.Min != nil || b.Met.Max != nil || b.Met.Earns != 0 || b.Partial != nil
	switch {
	case k.Credit != nil && banded:
		bad("a criterion earns by bands or by credit, never both")
		return errors.Join(errs...)
	case k.Credit != nil:
		k.Credit.validate(bad, "the credit")
		return errors.Join(errs...)
	case !banded && m.Value != nil:
		// A value measure with neither earns its average in proportion.
		return errors.Join(errs...)
	}
	if b.Met.Min == nil && b.Met.Max == nil {
		bad("the met band names min, max, or both, or the criterion names credit")
	}
	if b.Met.Earns != 0 {
		bad("the met band earns every point; earns is for partial")
	}
	if b.Partial != nil {
		if b.Partial.Min == nil && b.Partial.Max == nil {
			bad("the partial band names min, max, or both")
		}
		if b.Partial.Earns <= 0 || b.Partial.Earns >= 1 {
			bad("the partial band earns a share of the points above 0 and below 1")
		}
	}
	for _, band := range []*Band{&b.Met, b.Partial} {
		if band != nil && band.Min != nil && band.Max != nil && *band.Min > *band.Max {
			bad("a band's min is above its max")
		}
	}
	return errors.Join(errs...)
}

// Pack is the pack a rules or tier measure reads, or whose scope a
// subjects measure reads, and none for another.
func (m Measure) Pack() string {
	switch {
	case m.Rules != nil:
		return m.Rules.Pack
	case m.Tier != nil:
		return m.Tier.Pack
	case m.Subjects != nil && m.Subjects.In != nil:
		return m.Subjects.In.Pack
	case m.Value != nil && m.Value.In != nil:
		return m.Value.In.Pack
	}
	return ""
}

// credit is how a criterion earns in proportion: its own credit, or, for
// a value measure with no bands, its average as it reads; nil when it
// earns by bands.
func (c *Criterion) credit() *Credit {
	if c.Credit != nil {
		return c.Credit
	}
	b := c.Bands
	if c.Measure.Value != nil && b.Met.Min == nil && b.Met.Max == nil && b.Partial == nil {
		zero, all := 0.0, 100.0
		return &Credit{Floor: &zero, Target: &all}
	}
	return nil
}

// past is the way beyond a bound of credit: "below" or "above".
func past(c Credit, target bool) string {
	lower := *c.Floor > *c.Target
	if lower == target {
		return "below"
	}
	return "above"
}

// weightWords says how a share weighs its subjects.
func weightWords(w *Weight) string {
	if w == nil {
		return ""
	}
	keys := make([]string, 0, len(w.Values))
	for k := range w.Values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if w.Values[keys[i]] != w.Values[keys[j]] {
			return w.Values[keys[i]] > w.Values[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %s", k, num(w.Values[k])))
	}
	def := "1"
	if w.Default != nil {
		def = num(*w.Default)
	}
	return fmt.Sprintf(", each subject weighed by its %s (%s, any other %s; 1 for a kind that has no %s)", w.Field, strings.Join(parts, ", "), def, w.Field)
}

// Shares says whether the measure is a share, in percent.
func (m Measure) Shares() bool { return m.Query == nil }

// Unit is how the measure reads: % for a share, none for a number.
func (m Measure) Unit() string {
	if m.Shares() {
		return "%"
	}
	return ""
}

// Words say what the measure reads, for a person.
func (m Measure) Words() string {
	switch {
	case m.Rules != nil:
		var s string
		if m.Rules.Pack != "" {
			s = fmt.Sprintf("The share of the %s pack's subjects that pass %s", m.Rules.Pack, strings.Join(m.Rules.Rules, ", "))
		} else {
			s = fmt.Sprintf("The share of the subjects any of %s judges that pass every one of them that judges them, a rule with no data not a pass", strings.Join(m.Rules.Rules, ", "))
		}
		if m.Rules.Scope != "" {
			s += fmt.Sprintf(", among those in its %s scope", m.Rules.Scope)
		}
		if in := m.Rules.In; in != nil {
			s += fmt.Sprintf(", among those in the %s pack's %s scope", in.Pack, in.Scope)
		}
		return s + weightWords(m.Rules.Weight) + "."
	case m.Tier != nil:
		return fmt.Sprintf("The share of the %s pack's subjects at its %s tier or above.", m.Tier.Pack, m.Tier.AtLeast)
	case m.Coverage != nil:
		what := "the edition's lines"
		if m.Coverage.Lines != "edition" {
			what = "the " + m.Coverage.Lines + " set's lines"
		}
		if m.Coverage.Area != "" {
			what += " in " + m.Coverage.Area
		}
		if len(m.Coverage.Refs) > 0 {
			what = fmt.Sprintf("the %d lines it names", len(m.Coverage.Refs))
			if m.Coverage.Lines == "edition" {
				what += ", as the edition holds them,"
			} else {
				what += ", as the " + m.Coverage.Lines + " set holds them,"
			}
		}
		return "The share of " + what + " that at least one counted rule checks."
	case m.Subjects != nil:
		s := fmt.Sprintf("The share of the %s subjects", m.Subjects.Kind)
		if in := m.Subjects.In; in != nil {
			s += fmt.Sprintf(" in the %s pack's %s scope", in.Pack, in.Scope)
		}
		return s + " that pass every counted rule of every pack that applies to them, the packs sources bring included; a rule with no data is not a pass" + weightWords(m.Subjects.Weight) + "."
	case m.Value != nil:
		s := fmt.Sprintf("The average grade of the %s subjects", m.Value.Kind)
		if in := m.Value.In; in != nil {
			s += fmt.Sprintf(" in the %s pack's %s scope", in.Pack, in.Scope)
		}
		return s + fmt.Sprintf(" on their %s: each earns all of its grade at %s or %s, none at %s or %s, in proportion between, and none with no number", m.Value.Fact, num(*m.Value.Credit.Target), past(m.Value.Credit, true), num(*m.Value.Credit.Floor), past(m.Value.Credit, false)) + weightWords(m.Value.Weight) + "."
	case m.Query != nil:
		if m.Query.Value == Count {
			return fmt.Sprintf("How many rows the catalog's saved query %s matches.", m.Query.ID)
		}
		return fmt.Sprintf("The %s of the first row of the catalog's saved query %s.", m.Query.Value, m.Query.ID)
	}
	return ""
}
