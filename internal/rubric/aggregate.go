package rubric

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Bind readies the rubrics to score: each aggregate among scored gets its
// parts, from all, the rubrics the folder holds, and a category per part
// whose criteria are the part's, named part/criterion. A part among scored
// is scored; one that is not reads unknown and earns nothing. A part the
// folder does not hold, or parts that come back to the rubric that names
// them, refuse the aggregate. The rubrics are returned in scored's order;
// an aggregate is a bound copy, and the rest are as they were.
func Bind(scored, all []*Rubric) ([]*Rubric, error) {
	byID := map[string]*Rubric{}
	for _, r := range all {
		byID[r.ID] = r
	}
	on := map[string]bool{}
	for _, r := range scored {
		on[r.ID] = true
		if _, ok := byID[r.ID]; !ok {
			byID[r.ID] = r
		}
	}
	out := make([]*Rubric, 0, len(scored))
	var errs []error
	for _, r := range scored {
		b, err := bind(r, byID, on, nil)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, b)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func bind(r *Rubric, byID map[string]*Rubric, on map[string]bool, path []string) (*Rubric, error) {
	if !r.Aggregate() {
		return r, nil
	}
	for _, id := range path {
		if id == r.ID {
			return nil, fmt.Errorf("rubric %s: its parts come back to it: %s", path[0], strings.Join(append(path, r.ID), " > "))
		}
	}
	path = append(path[:len(path):len(path)], r.ID)
	c := *r
	c.Parts, c.Categories = make([]*Part, 0, len(r.Parts)), make([]*Category, 0, len(r.Parts))
	for _, p := range r.Parts {
		pr, ok := byID[p.Rubric]
		if !ok {
			return nil, fmt.Errorf("rubric %s names part %s, which the folder does not hold", r.ID, p.Rubric)
		}
		bp, err := bind(pr, byID, on, path)
		if err != nil {
			return nil, err
		}
		np := *p
		np.of = bp
		np.off = ""
		if !on[p.Rubric] {
			np.off = fmt.Sprintf("part %s is not scored: it is not in force", p.Rubric)
		}
		c.Parts = append(c.Parts, &np)
		cat := &Category{ID: p.Rubric, Title: bp.Title, About: p.About, Weight: p.Weight}
		for _, k := range bp.Criteria() {
			kk := *k
			kk.ID, kk.Category = p.Rubric+"/"+k.ID, p.Rubric
			cat.Criteria = append(cat.Criteria, &kk)
		}
		c.Categories = append(c.Categories, cat)
	}
	return &c, nil
}

// earned is what a part earns in its aggregate from its total: its
// weight times its score over its max, or, when its better is lower,
// times what it did not lose. Every way an aggregate is scored, its
// score, its what-ifs, and its cases, weighs a part by this one function.
func (p *Part) earned(total float64) float64 {
	good := total
	if p.of.Better == Lower {
		good = p.of.Max - total
	}
	return round(good * p.Weight / p.of.Max)
}

// points is the part's points as the aggregate's total reads them.
func (p *Part) points(agg Better, earned float64) float64 {
	if agg == Lower {
		return round(p.Weight - earned)
	}
	return earned
}

// readParts measures an aggregate's criteria, part by part: a part that
// is scored as its own rubric is, and one that is not as unknown.
func readParts(r *Rubric, idx *index) []Reading {
	var out []Reading
	for _, p := range r.Parts {
		if p.of == nil {
			continue
		}
		if p.off != "" {
			for range p.of.Criteria() {
				out = append(out, Reading{Reason: p.off, Needs: NeedsPart})
			}
			continue
		}
		out = append(out, readAll(p.of, idx)...)
	}
	return out
}

// partSum is a part's points as an excluding aggregate weighs them, in
// the part's own points and read the better way: what it earned, the
// points read, and the points that apply.
type partSum struct{ earned, read, applicable float64 }

// shares are the part's earned and read shares of what applies, and
// whether anything applies.
func (ps partSum) shares() (earned, read float64, applies bool) {
	if ps.applicable <= 0 {
		return 0, 0, false
	}
	return ps.earned / ps.applicable, ps.read / ps.applicable, true
}

// sumOf is a part's settled score as its sum.
func sumOf(s Score) partSum { return partSum{s.Earned, s.Read, s.Applicable} }

// settleParts scores an aggregate: each part settled as its own rubric
// from its readings, with the criteria named in met forwarded to it, and
// weighed into its category; the part's criteria come along, their points
// scaled into the aggregate, each rounded to a hundredth.
//
// An aggregate that excludes what is unread scores the sum of each part's
// weight times its earned share over the sum of its weight times its read
// share, and weighs the evidence the same way: a part nothing applies to
// is out of both.
func settleParts(r *Rubric, readings []Reading, at time.Time, met []string) Score {
	s := header(r, at)
	ex := r.excludes()
	i := 0
	known := 0.0
	var earnedAll, readAll, applicable float64
	for _, p := range r.Parts {
		if p.of == nil {
			s.Categories = append(s.Categories, CategoryScore{ID: p.Rubric, Title: p.Rubric, Max: p.Weight, Points: p.points(r.Better, 0), Applicable: p.Weight})
			applicable += p.Weight
			continue
		}
		n := len(p.of.Criteria())
		var fwd []string
		for _, id := range met {
			if rest, ok := strings.CutPrefix(id, p.Rubric+"/"); ok {
				fwd = append(fwd, rest)
			}
		}
		ps := Settle(p.of, readings[i:i+n], at, fwd...)
		i += n
		scale := p.Weight / p.of.Max
		cs := CategoryScore{ID: p.Rubric, Title: p.of.Title, Max: p.Weight, Evidence: ps.Evidence,
			Part: &PartScore{Rubric: p.of.ID, Version: p.of.Version, Hash: p.of.Hash, Better: p.of.Better, Max: p.of.Max, Subject: p.of.Subject, Total: ps.Total, Scored: p.off == ""}}
		var catEarned, catRead, catApp float64
		if ex {
			es, rs, applies := sumOf(ps).shares()
			catEarned, catRead = p.Weight*es, p.Weight*rs
			if applies {
				catApp = p.Weight
				scale = p.Weight / ps.Applicable
			}
			cs.Points = round(catEarned)
			if r.Better == Lower {
				cs.Points = round(catRead - catEarned)
			}
		} else {
			earned := p.earned(ps.Total)
			cs.Points = p.points(r.Better, earned)
			catEarned, catRead, catApp = earned, p.Weight*ps.Evidence/100, p.Weight
		}
		cs.Earned, cs.Read, cs.Applicable = round(catEarned), round(catRead), round(catApp)
		cs.Flagged = catApp > 0 && cs.Evidence < s.FlagBelow
		earnedAll += catEarned
		readAll += catRead
		applicable += catApp
		worst, worstLost := "", -1.0
		ref := p.of.Ref()
		for _, pc := range ps.Criteria {
			cr := pc
			cr.ID, cr.Category = p.Rubric+"/"+pc.ID, p.Rubric
			cr.Part = ref
			if pc.Part != "" {
				cr.Part = ref + "/" + pc.Part
			}
			cr.Max = round(pc.Max * scale)
			cr.Lost = round(pc.Lost * scale)
			cr.Points = round((pc.Max - pc.Lost) * scale)
			if r.Better == Lower {
				cr.Points = cr.Lost
			}
			out := pc.State == NotApplicable || (ex && pc.State == Unknown)
			// Not read in its part, or in an aggregate that excludes what
			// is unread: either way out of the score.
			cr.NotRead = pc.State == Unknown && (pc.NotRead || ex)
			if pc.State == NotApplicable || (ex && pc.State == Unknown && r.Better == Lower) {
				cr.Points = 0
			}
			cr.Digest = scaled(pc.Digest, p.Weight/p.of.Max)
			if !out && cr.Lost > worstLost {
				worst, worstLost = cr.ID, cr.Lost
			}
			s.Criteria = append(s.Criteria, cr)
		}
		cs.Worst = worst
		known += p.Weight * ps.Evidence / 100
		s.Total = round(s.Total + cs.Points)
		s.Categories = append(s.Categories, cs)
	}
	s.Earned, s.Read, s.Applicable = round(earnedAll), round(readAll), round(applicable)
	if ex {
		s.Total = over(r.Better, earnedAll, readAll, r.Max)
		s.Evidence = share100(readAll, applicable)
	} else {
		s.Evidence = round(known * 100 / r.Max)
	}
	s.Weakest = weakest(s.Categories, r.Better, ex)
	return s
}

// scaled is a part criterion's fingerprint in its aggregate: what it asks
// and what it is worth there, so a new weight, or a part's new max, is a
// move of the rubric.
func scaled(digest string, scale float64) string {
	sum := sha256.Sum256([]byte(digest + "@" + strconv.FormatFloat(scale, 'g', -1, 64)))
	return hex.EncodeToString(sum[:8])
}

// Weigh is an aggregate's total and evidence from its parts' totals, as
// its cases give them, with each part's read share, its evidence in
// percent, from read: a part named is scored, with the evidence read
// gives it or all of it, and one left out is not scored and earns
// nothing. It weighs by the functions the score does.
func Weigh(r *Rubric, totals, read map[string]float64) (total, evidence float64) {
	if r.excludes() {
		var earned, readAll, applicable float64
		for _, p := range r.Parts {
			if p.of == nil {
				continue
			}
			applicable += p.Weight
			t, ok := totals[p.Rubric]
			if !ok {
				continue
			}
			ps := p.sum(t, readShare(read, p.Rubric))
			es, rs, _ := ps.shares()
			earned += p.Weight * es
			readAll += p.Weight * rs
		}
		return over(r.Better, earned, readAll, r.Max), share100(readAll, applicable)
	}
	known := 0.0
	for _, p := range r.Parts {
		earned := 0.0
		if t, ok := totals[p.Rubric]; ok && p.of != nil {
			earned = p.earned(t)
			known += p.Weight * readShare(read, p.Rubric) / 100
		}
		total = round(total + p.points(r.Better, earned))
	}
	return total, round(known * 100 / r.Max)
}

func readShare(read map[string]float64, id string) float64 {
	if v, ok := read[id]; ok {
		return v
	}
	return 100
}

// sum is a part's sum from its total and its evidence, as a case gives
// them: all of its points apply, its evidence's share of them was read,
// and what it earned is its total read the better way, of all its points
// or, when the part excludes what is unread, of the points read.
func (p *Part) sum(total, evidence float64) partSum {
	good := total
	if p.of.Better == Lower {
		good = p.of.Max - total
	}
	read := p.of.Max * evidence / 100
	if p.of.excludes() {
		good = good * read / p.of.Max
	}
	return partSum{earned: good, read: read, applicable: p.of.Max}
}
