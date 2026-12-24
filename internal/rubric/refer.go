package rubric

import (
	"fmt"
	"slices"

	"github.com/orchard-suite/trellis/internal/pack"
)

// Refer holds a rubric's measures to the pack set it is scored with: each
// pack, rule, scope, tier, and set of lines it names exists, so a name
// written wrong refuses the rubric instead of reading unknown every pass.
// A pack a source brings is known only when it is brought: a measure on
// one is held to it then, and reads unknown until it is. A subjects
// measure's kind must be one a pack of the set judges, unless the set
// waits on packs sources bring, whose rules are known only when brought.
// An aggregate
// names no measure of its own: each part in force is held to the set as
// its own rubric, and a part that is not reads unknown.
func Refer(r *Rubric, set *pack.Set) []string {
	return refer(r, set, len(set.Fed) > 0)
}

// ReferOffline is Refer before an install: what packs sources bring is
// not known at all, so a kind no pack of the set judges is left to the
// install, not refused. It gives the problems and what it left.
func ReferOffline(r *Rubric, set *pack.Set) (problems, left []string) {
	problems = refer(r, set, true)
	for _, c := range r.Criteria() {
		if m := c.Measure.Subjects; m != nil && !judges(set, m.Kind) {
			left = append(left, fmt.Sprintf("%s: criterion %s reads %s subjects, which no pack file judges: a source must bring a pack that does", r.ID, c.ID, m.Kind))
		}
	}
	return problems, left
}

// judges says whether a rule of a pack of the set judges the kind.
func judges(set *pack.Set, kind string) bool {
	return slices.ContainsFunc(set.Rules(), func(x *pack.Rule) bool { return x.Kind == kind })
}

func refer(r *Rubric, set *pack.Set, brought bool) []string {
	if r.Aggregate() {
		return nil
	}
	var problems []string
	bad := func(c *Criterion, format string, a ...any) {
		problems = append(problems, fmt.Sprintf("%s: criterion %s: %s", r.ID, c.ID, fmt.Sprintf(format, a...)))
	}
	packOf := func(c *Criterion, id string) *pack.Pack {
		if p, ok := set.Pack(id); ok {
			return p
		}
		if _, fed := set.Fed[id]; !fed {
			bad(c, "names pack %s, which the set does not judge", id)
		}
		return nil
	}
	for _, c := range r.Criteria() {
		m := c.Measure
		switch {
		case m.Rules != nil:
			p := packOf(c, m.Rules.Pack)
			if p == nil {
				continue
			}
			for _, id := range m.Rules.Rules {
				if !slices.ContainsFunc(p.Rules, func(x *pack.Rule) bool { return x.ID == id }) {
					bad(c, "names rule %s, which pack %s does not have", id, p.ID)
				}
			}
			if m.Rules.Scope != "" && !p.HasScope(m.Rules.Scope) {
				bad(c, "names scope %s, which pack %s does not have", m.Rules.Scope, p.ID)
			}
		case m.Tier != nil:
			if p := packOf(c, m.Tier.Pack); p != nil && !slices.Contains(p.Tiers, m.Tier.AtLeast) {
				bad(c, "names tier %s, which pack %s does not have", m.Tier.AtLeast, p.ID)
			}
		case m.Subjects != nil:
			if !brought && !judges(set, m.Subjects.Kind) {
				bad(c, "reads %s subjects, which no pack the set judges with judges", m.Subjects.Kind)
			}
			if in := m.Subjects.In; in != nil {
				if p := packOf(c, in.Pack); p != nil && !p.HasScope(in.Scope) {
					bad(c, "names scope %s, which pack %s does not have", in.Scope, p.ID)
				}
			}
		case m.Coverage != nil:
			if _, ok := set.Standard[m.Coverage.Lines]; !ok {
				bad(c, "reads the lines of %s, which is neither the edition nor a built-in set", m.Coverage.Lines)
			}
		}
	}
	return problems
}
