package aprl

import (
	"sort"
	"strings"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// Row is one resource a recommendation's query returned, with what the
// query says of it.
type Row struct {
	Resource string
	Params   []string
}

// Read is one pass's reading: the estate's resources of the library's
// types, by type, lower case; what each recommendation's query returned,
// by its guid; and the queries that failed, with why.
type Read struct {
	Resources map[string][]string
	Found     map[string][]Row
	Failed    map[string]string
}

// Shaped is a reading in trellis's terms.
type Shaped struct {
	// Pack is nil when the estate has no resource of a type the library
	// has a recommendation for.
	Pack     *pack.Pack
	Verdicts passthrough.Verdicts
	Skipped  []string
}

// Shape makes a reading into a pack and verdicts. Each recommendation over
// a type the estate has is a rule: a resource its query returned fails it,
// every other resource of the type passes it, and when its query failed,
// none of them has data.
func Shape(lib Library, r Read, s passthrough.Settings) (Shaped, error) {
	out := Shaped{Verdicts: passthrough.Verdicts{}}
	var rules []passthrough.Rule
	var recs []Recommendation
	for _, rec := range lib.Recommendations {
		if len(r.Resources[listed(rec.Type)]) == 0 {
			continue
		}
		recs = append(recs, rec)
		rules = append(rules, passthrough.Rule{
			ID: rec.GUID, Title: rec.Title, Fix: fix(rec),
			Category: rec.Control, Grade: rec.Impact,
			Controls: []string{"waf:Reliability", "aprl:" + rec.Control},
			Query:    rec.Query + "\n| where tolower(tostring(id)) == '{subject}'",
			Version:  lib.Commit,
		})
	}
	p, ids, skipped, err := s.Build(rules)
	if err != nil {
		return out, err
	}
	out.Pack, out.Skipped = p, skipped
	for _, rec := range recs {
		id, ok := ids[rec.GUID]
		if !ok {
			continue
		}
		resources := r.Resources[listed(rec.Type)]
		if why, failed := r.Failed[rec.GUID]; failed {
			for _, res := range resources {
				out.Verdicts.Put(res, id, passthrough.Verdict{State: passthrough.Unknown, Azure: "query failed", Detail: "The library's query could not run: " + clip(why)})
			}
			continue
		}
		found := map[string]Row{}
		for _, row := range r.Found[rec.GUID] {
			if res := resourceID(row.Resource); res != "" {
				found[res] = row
			}
		}
		for _, res := range resources {
			if _, failing := found[res]; !failing {
				out.Verdicts.Put(res, id, passthrough.Verdict{State: passthrough.Pass, Azure: "not returned", Detail: "The library's query does not return it"})
			}
		}
		keys := make([]string, 0, len(found))
		for k := range found {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, res := range keys {
			detail := "The Azure Proactive Resiliency Library finds it does not meet this"
			if said := params(found[res].Params); said != "" {
				detail += ": " + said
			}
			out.Verdicts.Put(res, id, passthrough.Verdict{State: passthrough.Fail, Azure: "returned", Detail: detail})
		}
	}
	return out, nil
}

// fix is what the library says to do, and where it says more.
func fix(rec Recommendation) string {
	about := strings.Join(strings.Fields(rec.About), " ")
	if about == "" {
		about = rec.Title
	}
	if !strings.HasSuffix(about, ".") {
		about += "."
	}
	if rec.Link != "" {
		about += " See " + rec.Link + "."
	}
	return about
}

// resourceID is a returned id as the subject's key: lower case, and a
// subscription the query returns by its bare id under its full one.
func resourceID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if id != "" && !strings.HasPrefix(id, "/") {
		id = "/subscriptions/" + id
	}
	return id
}

// params joins what a query says of a resource, leaving out the empty.
func params(sets []string) string {
	var out []string
	seen := map[string]bool{}
	for _, set := range sets {
		var parts []string
		for _, p := range strings.Split(set, "; ") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		if joined := strings.Join(parts, ", "); joined != "" && !seen[joined] {
			seen[joined] = true
			out = append(out, joined)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}
