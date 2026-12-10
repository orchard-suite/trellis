package azuredefender

import (
	"fmt"
	"sort"
	"strings"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources/azurepolicy"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// Assessment is one row of Defender's assessments: one recommendation on
// one resource. Ids are lower case.
type Assessment struct {
	ID string `json:"id"`
	// Name is the assessment's key, the same for every resource it judges.
	Name     string `json:"name"`
	Resource string `json:"resource"`
	// Code is Defender's verdict: Healthy, Unhealthy, or NotApplicable.
	Code        string   `json:"code"`
	Cause       string   `json:"cause"`
	Description string   `json:"description"`
	Title       string   `json:"title"`
	Severity    string   `json:"severity"`
	Remediation string   `json:"remediation"`
	Categories  []string `json:"categories"`
	// Policy is the policy definition Defender judges it by, when it is one.
	Policy string `json:"policy"`
	// Source is where the resource is: Azure, or outside it through a
	// connector or an agent.
	Source string `json:"source"`
	// Gone says Resource Graph does not list the resource. Only an Azure
	// resource is listed there, so only an Azure one is deleted when gone.
	Gone azure.Bool `json:"gone"`
}

// Deleted says the resource is an Azure resource Azure no longer has.
func (a Assessment) Deleted() bool { return bool(a.Gone) && strings.EqualFold(a.Source, "Azure") }

// Defender's verdicts, as Resource Graph writes them.
const (
	Healthy       = "Healthy"
	Unhealthy     = "Unhealthy"
	NotApplicable = "NotApplicable"
	exempt        = "Exempt"
)

// Exempt says Defender exempts the resource: it writes an exempt one as not
// applicable, with the cause Exempt.
func (a Assessment) Exempt() bool {
	return a.Code == NotApplicable && strings.EqualFold(a.Cause, exempt)
}

// Read is one pass's reading of Defender: its assessments, and when any is
// exempt, Azure Policy's exempt states and its exemptions.
type Read struct {
	Assessments []Assessment
	States      []azurepolicy.State
	Exemptions  []azurepolicy.Exemption
}

// Shaped is a reading in trellis's terms.
type Shaped struct {
	// Pack is nil when Defender holds no assessment.
	Pack     *pack.Pack
	Verdicts passthrough.Verdicts
	Waivers  []estate.Waiver
	Skipped  []string
	// Gone counts the assessments left out because their resource was
	// deleted.
	Gone int
}

// Shape makes a reading into a pack, verdicts, and waivers. Every
// assessment Defender holds on a resource that exists is a rule. An
// assessment of a deleted resource judges nothing.
func Shape(r Read, s Settings) (Shaped, error) {
	out := Shaped{Verdicts: passthrough.Verdicts{}}
	var as []Assessment
	for _, a := range r.Assessments {
		if a.Deleted() {
			out.Gone++
			continue
		}
		as = append(as, a)
	}
	sort.Slice(as, func(i, j int) bool { return as[i].ID < as[j].ID })
	rules := map[string]passthrough.Rule{}
	for _, a := range as {
		if a.Name == "" || a.Resource == "" {
			out.Skipped = append(out.Skipped, fmt.Sprintf("assessment %s names no key or no resource", a.ID))
			continue
		}
		if _, ok := rules[a.Name]; ok {
			continue
		}
		cats := append([]string(nil), a.Categories...)
		sort.Strings(cats)
		category := ""
		if len(cats) > 0 {
			category = cats[0]
		}
		rules[a.Name] = passthrough.Rule{
			ID: a.Name, Title: a.Title, Fix: fix(a.Remediation),
			Category: category, Grade: a.Severity, Controls: []string{"waf:Security"},
			Query:   "securityresources | where type =~ 'microsoft.security/assessments' | where name =~ '" + a.Name + "' and tolower(tostring(properties.resourceDetails.Id)) == '{subject}'",
			Version: a.Policy,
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

	for _, a := range as {
		id, ok := ids[a.Name]
		if !ok || a.Resource == "" {
			continue
		}
		v, covering, judged := verdict(a, r)
		if !judged {
			continue
		}
		out.Verdicts.Put(a.Resource, id, v)
		if covering != nil {
			w := azurepolicy.ExemptionWaiver(covering, s.Owner, s.Control)
			w.Rule, w.Subject = id, a.Resource
			out.Waivers = append(out.Waivers, w)
		}
	}
	return out, nil
}

func fix(remediation string) string {
	const exemptIt = "Or exempt it in Defender for Cloud with a reason, an owner, and an end."
	r := strings.Join(strings.Fields(remediation), " ")
	if r == "" {
		return "Do what Defender for Cloud recommends. " + exemptIt
	}
	if !strings.HasSuffix(r, ".") {
		r += "."
	}
	return r + " " + exemptIt
}

// verdict is Defender's verdict of one assessment, and when Defender
// exempts it, the exemptions that cover it. judged is false for one
// Defender finds not applicable for any other reason: the rule does not
// hold for that resource.
func verdict(a Assessment, r Read) (v passthrough.Verdict, covering []azurepolicy.Exemption, judged bool) {
	v.Azure = a.Code
	why := strings.TrimSpace(a.Description)
	switch {
	case a.Code == Healthy:
		v.State, v.Detail = passthrough.Pass, "Defender for Cloud finds it healthy"
	case a.Code == Unhealthy:
		v.State, v.Detail = passthrough.Fail, "Defender for Cloud finds it unhealthy"
		if why != "" && !strings.EqualFold(why, Unhealthy) {
			v.Detail += ": " + why
		}
	case a.Exempt():
		v.State, v.Azure = passthrough.Fail, NotApplicable+"/"+exempt
		covering = exemptions(a, r)
		if covering == nil {
			v.Detail = "Defender for Cloud exempts it, but trellis read no exemption that covers it"
			break
		}
		names := make([]string, 0, len(covering))
		for _, e := range covering {
			names = append(names, e.Name)
		}
		sort.Strings(names)
		v.Detail = "Defender for Cloud exempts it: " + strings.Join(names, "; ")
	case a.Code == NotApplicable:
		return v, nil, false
	default:
		v.State, v.Detail = passthrough.Unknown, "Defender for Cloud could not judge it: "+a.Code
	}
	return v, covering, true
}

// exemptions are the exemptions behind an exempt assessment: Defender
// exempts through Azure Policy, so each exempt state of the assessment's
// policy on its resource needs one that covers it, or none counts.
func exemptions(a Assessment, r Read) []azurepolicy.Exemption {
	if a.Policy == "" {
		return nil
	}
	var covering []azurepolicy.Exemption
	seen := map[string]bool{}
	states := 0
	for _, st := range r.States {
		if st.Resource != a.Resource || st.Definition != a.Policy {
			continue
		}
		states++
		found := false
		for _, e := range r.Exemptions {
			if !azurepolicy.Covers(e, st) {
				continue
			}
			found = true
			if !seen[e.ID] {
				seen[e.ID] = true
				covering = append(covering, e)
			}
		}
		if !found {
			return nil
		}
	}
	if states == 0 {
		return nil
	}
	return covering
}
