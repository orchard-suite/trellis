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
				out = append(out, Reading{Reason: p.off})
			}
			continue
		}
		out = append(out, readAll(p.of, idx)...)
	}
	return out
}

// settleParts scores an aggregate: each part settled as its own rubric
// from its readings, with the criteria named in met forwarded to it, and
// weighed into its category; the part's criteria come along, their points
// scaled into the aggregate, each rounded to a hundredth.
func settleParts(r *Rubric, readings []Reading, at time.Time, met []string) Score {
	s := header(r, at)
	i := 0
	known := 0.0
	for _, p := range r.Parts {
		if p.of == nil {
			s.Categories = append(s.Categories, CategoryScore{ID: p.Rubric, Title: p.Rubric, Max: p.Weight, Points: p.points(r.Better, 0)})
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
		earned := p.earned(ps.Total)
		cs := CategoryScore{ID: p.Rubric, Title: p.of.Title, Max: p.Weight, Points: p.points(r.Better, earned), Evidence: ps.Evidence,
			Part: &PartScore{Rubric: p.of.ID, Version: p.of.Version, Hash: p.of.Hash, Better: p.of.Better, Max: p.of.Max, Subject: p.of.Subject, Total: ps.Total, Scored: p.off == ""}}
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
			cr.Digest = scaled(pc.Digest, scale)
			if cr.Lost > worstLost {
				worst, worstLost = cr.ID, cr.Lost
			}
			s.Criteria = append(s.Criteria, cr)
		}
		cs.Worst = worst
		known += p.Weight * ps.Evidence / 100
		s.Total = round(s.Total + cs.Points)
		s.Categories = append(s.Categories, cs)
	}
	s.Evidence = round(known * 100 / r.Max)
	s.Weakest = weakest(s.Categories, r.Better)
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
// its cases give them: a part named is scored with full evidence, and one
// left out is not scored and earns nothing. It weighs by the function the
// score does.
func Weigh(r *Rubric, totals map[string]float64) (total, evidence float64) {
	known := 0.0
	for _, p := range r.Parts {
		earned := 0.0
		if t, ok := totals[p.Rubric]; ok && p.of != nil {
			earned = p.earned(t)
			known += p.Weight
		}
		total = round(total + p.points(r.Better, earned))
	}
	return total, round(known * 100 / r.Max)
}
