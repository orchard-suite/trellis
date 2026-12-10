package azureadvisor

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// Recommendation is one row of Advisor's recommendations: one type of
// recommendation on one resource. Ids are lower case.
type Recommendation struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Recommendation is the recommendation type's id.
	Recommendation string `json:"recommendation"`
	Resource       string `json:"resource"`
	Category       string `json:"category"`
	Impact         string `json:"impact"`
	Problem        string `json:"problem"`
	Solution       string `json:"solution"`
	// Status is Advisor's recommendationStatus: New, InProgress,
	// Completed, Postponed, or Dismissed.
	Status string `json:"status"`
	// Completion says who completed it: SystemVerified or MarkedByUser.
	Completion string `json:"completion"`
	Updated    string `json:"updated"`
	// Gone says Resource Graph no longer lists the resource: it was
	// deleted, and Advisor has not yet dropped the recommendation.
	Gone azure.Bool `json:"gone"`
}

// Suppression is a postponement or dismissal of one recommendation, made
// under it: its id holds the recommendation's name.
type Suppression struct {
	ID string `json:"id"`
	// TTL is how long it lasts, -1 for a dismissal that never ends.
	TTL     string `json:"ttl"`
	Expires string `json:"expires"`
}

// Read is one pass's reading of Advisor.
type Read struct {
	Recommendations []Recommendation
	Suppressions    []Suppression
}

// Advisor's statuses, as Resource Graph writes them.
const (
	Active     = "New"
	InProgress = "InProgress"
	Completed  = "Completed"
	Postponed  = "Postponed"
	Dismissed  = "Dismissed"

	SystemVerified = "SystemVerified"
)

// Shaped is a reading in trellis's terms.
type Shaped struct {
	// Pack is nil when Advisor holds no recommendation.
	Pack     *pack.Pack
	Verdicts passthrough.Verdicts
	Waivers  []estate.Waiver
	Skipped  []string
	// Gone counts the recommendations left out because their resource
	// was deleted.
	Gone int
}

// Shape makes a reading into a pack, verdicts, and waivers. Every
// recommendation type Advisor raised on a resource that exists is a rule;
// a resource it raised one on is failing until Advisor verifies it done.
// A recommendation on a deleted resource judges nothing.
func Shape(r Read, s passthrough.Settings) (Shaped, error) {
	out := Shaped{Verdicts: passthrough.Verdicts{}}
	var recs []Recommendation
	for _, rec := range r.Recommendations {
		if rec.Gone {
			out.Gone++
			continue
		}
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].ID < recs[j].ID })
	rules := map[string]passthrough.Rule{}
	for _, rec := range recs {
		if rec.Recommendation == "" || rec.Resource == "" {
			out.Skipped = append(out.Skipped, fmt.Sprintf("recommendation %s names no type or no resource", rec.ID))
			continue
		}
		if _, ok := rules[rec.Recommendation]; ok {
			continue
		}
		rules[rec.Recommendation] = passthrough.Rule{
			ID: rec.Recommendation, Title: rec.Problem, Fix: fix(rec.Solution),
			Category: rec.Category, Grade: rec.Impact, Controls: controls(rec.Category),
			Query: "advisorresources | where type =~ 'microsoft.advisor/recommendations' | where tolower(tostring(properties.resourceMetadata.resourceId)) == '{subject}' and properties.recommendationTypeId =~ '" + rec.Recommendation + "'",
		}
	}
	list := make([]passthrough.Rule, 0, len(rules))
	for _, rl := range rules {
		list = append(list, rl)
	}
	p, ids, skipped, err := s.Build(list)
	if err != nil {
		return out, err
	}
	out.Pack, out.Skipped = p, append(out.Skipped, skipped...)

	suppressed := map[string][]Suppression{}
	for _, sup := range r.Suppressions {
		if name := recommendationOf(sup.ID); name != "" {
			suppressed[name] = append(suppressed[name], sup)
		}
	}
	type pair struct{ resource, rule string }
	byPair := map[pair][]Recommendation{}
	var order []pair
	for _, rec := range recs {
		id, ok := ids[rec.Recommendation]
		if !ok || rec.Resource == "" {
			continue
		}
		k := pair{rec.Resource, id}
		if _, seen := byPair[k]; !seen {
			order = append(order, k)
		}
		byPair[k] = append(byPair[k], rec)
	}
	for _, k := range order {
		v, waived := verdict(byPair[k])
		out.Verdicts.Put(k.resource, k.rule, v)
		if len(waived) > 0 {
			w := waiver(waived, suppressed)
			w.Rule, w.Subject = k.rule, k.resource
			out.Waivers = append(out.Waivers, w)
		}
	}
	return out, nil
}

func fix(solution string) string {
	solution = strings.TrimRight(strings.TrimSpace(solution), ".")
	if solution == "" {
		return "Do what Azure Advisor recommends, or postpone it in Advisor while an exception stands."
	}
	return solution + "."
}

func controls(category string) []string {
	if c := frameworks[category]; c != "" {
		return []string{c}
	}
	return nil
}

// recommendationOf is the name of the recommendation a suppression is
// made under.
func recommendationOf(id string) string {
	before, _, ok := strings.Cut(strings.ToLower(id), "/suppressions/")
	if !ok {
		return ""
	}
	return before[strings.LastIndex(before, "/")+1:]
}

// verdict is Advisor's verdict over every recommendation of one type on
// one resource, the worst of them, and the recommendations whose
// postponement or dismissal stands behind a failure. A failure Advisor
// still raises gets no waiver, whatever else is postponed.
func verdict(recs []Recommendation) (passthrough.Verdict, []Recommendation) {
	var worst, held *passthrough.Verdict
	var waived []Recommendation
	for _, rec := range recs {
		v := one(rec)
		switch {
		case rec.Status == Postponed || rec.Status == Dismissed:
			waived = append(waived, rec)
			if held == nil {
				held = &v
			}
		case worst == nil:
			worst = &v
		default:
			*worst = passthrough.Worse(*worst, v)
		}
	}
	switch {
	case worst != nil && worst.State == passthrough.Fail:
		return *worst, nil
	case held != nil:
		return *held, waived
	}
	return *worst, nil
}

// one is Advisor's verdict of one recommendation.
func one(rec Recommendation) passthrough.Verdict {
	v := passthrough.Verdict{Azure: rec.Status}
	problem := strings.TrimRight(strings.TrimSpace(rec.Problem), ".")
	switch rec.Status {
	case Active, "":
		v.State, v.Detail = passthrough.Fail, "Azure Advisor recommends: "+problem
		v.Azure = Active
	case InProgress:
		v.State, v.Detail = passthrough.Fail, "Azure Advisor recommends, in progress: "+problem
	case Postponed:
		v.State, v.Detail = passthrough.Fail, "Azure Advisor recommends, postponed: "+problem
	case Dismissed:
		v.State, v.Detail = passthrough.Fail, "Azure Advisor recommends, dismissed: "+problem
	case Completed:
		v.Azure = Completed + "/" + rec.Completion
		if rec.Completion == SystemVerified {
			v.State, v.Detail = passthrough.Pass, "Azure Advisor verified it done"
		} else {
			v.State, v.Detail = passthrough.Unknown, "Marked done in Azure Advisor ("+rec.Completion+"); Advisor has not verified it yet"
		}
	default:
		v.State, v.Detail = passthrough.Unknown, "Azure Advisor says "+rec.Status
	}
	return v
}

// waiver is the postponements and dismissals behind one failure, as one
// waiver. Advisor records no owner and no reason a person gives, so a
// waiver from Advisor alone never counts: the board shows it, and why. It
// ends at the earliest postponement's end; a dismissal never ends.
func waiver(recs []Recommendation, suppressed map[string][]Suppression) estate.Waiver {
	w := estate.Waiver{Category: estate.Accepted}
	var reasons, ids []string
	var end, granted time.Time
	forever := false
	for _, rec := range recs {
		if rec.Status == Dismissed {
			reasons = appendNew(reasons, "Dismissed in Azure Advisor")
		} else {
			reasons = appendNew(reasons, "Postponed in Azure Advisor")
		}
		if t, err := time.Parse(time.RFC3339Nano, rec.Updated); err == nil && (granted.IsZero() || t.Before(granted)) {
			granted = t
		}
		sups := suppressed[rec.Name]
		if len(sups) == 0 {
			ids = append(ids, rec.ID)
			forever = true
			continue
		}
		for _, sup := range sups {
			ids = append(ids, sup.ID)
			t, err := time.Parse(time.RFC3339Nano, sup.Expires)
			switch {
			case strings.TrimSpace(sup.TTL) == "-1" || err != nil:
				forever = true
			case end.IsZero() || t.Before(end):
				end = t
			}
		}
	}
	w.Reason = strings.Join(reasons, "; ")
	w.ID = strings.Join(ids, ", ")
	w.GrantedAt = granted.UTC()
	if !forever && !end.IsZero() {
		w.ExpiresAt = end.UTC()
	}
	return w
}

func appendNew(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
