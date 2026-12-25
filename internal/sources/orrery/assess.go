package orrery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/orchard-suite/trellis/internal/board"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/rubric"
)

// RubricCards asks the sink to put one hub scorecard per rubric, on the
// assessment blueprint, with one rule per criterion judged by the
// assessment's checks. "{rubric}" in the settings is the rubric's id, with
// every character a hub id does not take turned to "_".
type RubricCards struct {
	// ID is the scorecard's id; trellis_rubric_{rubric} when empty.
	ID string `yaml:"id"`
	// Link is where a person reads a scorecard, with "{id}" for its id,
	// such as https://catalog.example.test/scorecards/{id}; empty links
	// none.
	Link string `yaml:"link"`
}

func (c *RubricCards) idOf(id string) string {
	tpl := c.ID
	if tpl == "" {
		tpl = "trellis_rubric_{rubric}"
	}
	return strings.ReplaceAll(tpl, "{rubric}", relationName(id))
}

func (c *RubricCards) linkOf(id string) string {
	if c == nil || c.Link == "" {
		return ""
	}
	return strings.ReplaceAll(c.Link, "{id}", url.PathEscape(c.idOf(id)))
}

// UseRubricCards puts a scorecard per rubric each pass.
func (s *Sink) UseRubricCards(c *RubricCards) { s.rubricCards = c }

func (s *Sink) writesRubrics() bool {
	return s.names[roleAssessment] != "" || s.names[roleCategory] != "" || s.names[roleCriterion] != "" || s.names[roleRubric] != ""
}

// AssessmentKey is the key of a score's assessment: rubric/kind/subject.
func AssessmentKey(sc rubric.Score) string {
	return assessmentKey(sc.Rubric, sc.Subject)
}

func assessmentKey(id string, subject rubric.Ref) string {
	return id + "/" + subject.Kind + "/" + subject.Key
}

// criterionKey is a criterion's key under its assessment: the category
// and the criterion's id, or, for an aggregate's criterion, whose id
// already starts with its part, the id alone.
func criterionKey(key string, c rubric.CriterionScore) string {
	if c.Part != "" {
		return key + "/" + c.ID
	}
	return key + "/" + c.Category + "/" + c.ID
}

// Assessments are each score of the pass as the catalog holds it: the
// assessment, its categories, its criteria, and one entity per version of
// the rubric, each into the blueprint the estate names for its role.
func (s *Sink) Assessments(snap *board.Snapshot) []Entity {
	refs := map[string]*estate.Ref{}
	for _, sv := range snap.Evaluation.Subjects {
		if sv.Ref != nil {
			refs[sv.Kind+"\x00"+sv.Key] = sv.Ref
		}
	}
	rubrics := map[string]*rubric.Rubric{}
	for _, r := range snap.Rubrics {
		rubrics[r.ID] = r
	}
	scoredNow := map[string]bool{}
	for _, d := range snap.Scores {
		scoredNow[d.Score.Rubric] = true
	}
	var out []Entity
	for _, d := range snap.Scores {
		sc := d.Score
		r := rubrics[sc.Rubric]
		key := AssessmentKey(sc)
		link := s.board + "/?view=scores&rubric=" + url.QueryEscape(sc.Rubric)
		scored := snap.RefreshedAt.UTC().Format(time.RFC3339)
		versionKey := fmt.Sprintf("%s@v%d", sc.Rubric, sc.Version)
		if bp := s.names[roleAssessment]; bp != "" {
			checks := map[string]any{}
			for _, c := range sc.Criteria {
				checks[c.ID] = c.Check()
			}
			fields := map[string]any{
				"rubric": sc.Rubric, "kind": sc.Subject.Kind, "subject": sc.Subject.Key,
				"score": sc.Total, "max": sc.Max, "better": string(sc.Better), "weakest": sc.Weakest, "evidence": sc.Evidence,
				"rubric_version": sc.Version, "rubric_hash": sc.Hash, "last_scored": scored, "change_1d": d.Diff.Change,
				"checks": checks, "board": link, "provisional": sc.Provisional,
			}
			if d.Document != "" {
				fields["document"] = d.Document
			}
			if l := s.rubricCards.linkOf(sc.Rubric); l != "" {
				fields["scorecard"] = l
			}
			rels := map[string]any{}
			s.relate(rels, refs[sc.Subject.Kind+"\x00"+sc.Subject.Key])
			if r != nil {
				if r.Report != "" {
					fields["report"] = r.Report
				}
				if r.Owner != nil {
					fields["owner"] = r.Owner.Key
					s.relate(rels, refs[r.Owner.Kind+"\x00"+r.Owner.Key])
				}
			}
			if s.names[roleRubric] != "" {
				rels["rubric"] = s.names[roleRubric] + ":" + versionKey
			}
			out = append(out, Entity{Blueprint: bp, Key: key, Title: sc.Title + ": " + sc.Subject.Key, Fields: fields, Relations: rels})
		}
		if bp := s.names[roleCategory]; bp != "" {
			for _, c := range sc.Categories {
				rels := map[string]any{}
				fields := map[string]any{
					"rubric": sc.Rubric, "category": c.ID, "points": c.Points, "max": c.Max, "evidence": c.Evidence, "worst": c.Worst,
					"flagged": c.Flagged, "board": link + "&category=" + url.QueryEscape(c.ID),
				}
				if a := s.names[roleAssessment]; a != "" {
					rels["assessment"] = a + ":" + key
					// An aggregate's category is a part: it links to the
					// part's own assessment when this pass wrote one.
					if p := c.Part; p != nil && p.Scored && scoredNow[p.Rubric] {
						rels["part"] = a + ":" + assessmentKey(p.Rubric, p.Subject)
					}
				}
				if p := c.Part; p != nil {
					fields["part"], fields["part_version"], fields["part_score"], fields["part_max"], fields["part_scored"] = p.Rubric, p.Version, p.Total, p.Max, p.Scored
				}
				out = append(out, Entity{Blueprint: bp, Key: key + "/" + c.ID, Title: sc.Title + ": " + c.Title, Relations: rels, Fields: fields})
			}
		}
		if bp := s.names[roleCriterion]; bp != "" {
			gains := map[string]float64{}
			kinds := map[string]rubric.ActionKind{}
			for _, a := range append(append([]rubric.Action{}, d.Actions.Actions...), d.Actions.Measure...) {
				gains[a.Criterion], kinds[a.Criterion] = a.Gain, a.Kind
			}
			for _, c := range sc.Criteria {
				fields := map[string]any{
					"rubric": sc.Rubric, "category": c.Category, "criterion": c.ID, "state": c.Shown(),
					"points": c.Points, "max": c.Max, "lost": c.Lost, "evidence": c.Evidence, "gain": gains[c.ID],
					"rule": strings.Join(c.Reading.Rules, ", "), "findings": c.Reading.Findings,
					"board": link + "&criterion=" + url.QueryEscape(c.ID),
				}
				if c.Measure != nil {
					fields["measure"] = *c.Measure
				}
				if k := kinds[c.ID]; k != "" {
					fields["action_kind"] = string(k)
				}
				if c.Unit != "" {
					fields["unit"] = c.Unit
				}
				if c.Reading.Reason != "" {
					fields["reason"] = c.Reading.Reason
				}
				if c.Part != "" {
					fields["part"] = c.Part
				}
				if r != nil {
					if k, ok := r.Criterion(c.ID); ok {
						fields["action"], fields["effort"] = strings.TrimSpace(k.Action), string(k.Effort)
						refs := k.Refs
						if refs == nil {
							refs = []string{}
						}
						fields["refs"] = refs
					}
				}
				rels := map[string]any{}
				if cat := s.names[roleCategory]; cat != "" {
					rels["category"] = cat + ":" + key + "/" + c.Category
				}
				if a := s.names[roleAssessment]; a != "" {
					rels["assessment"] = a + ":" + key
				}
				out = append(out, Entity{Blueprint: bp, Key: criterionKey(key, c), Title: sc.Title + ": " + c.Title, Fields: fields, Relations: rels})
			}
		}
	}
	if bp := s.names[roleRubric]; bp != "" {
		docs := map[string]string{}
		for _, d := range snap.Scores {
			docs[d.Score.Rubric] = d.Document
		}
		for _, r := range snap.Rubrics {
			for _, ch := range r.Changes {
				fields := map[string]any{"rubric": r.ID, "version": ch.Version, "current": ch.Version == r.Version, "changed": strings.TrimSpace(ch.What)}
				if day, err := time.Parse(time.DateOnly, ch.Date); err == nil {
					fields["released"] = day.UTC().Format(time.RFC3339)
				}
				if ch.Record != "" {
					fields["record"] = ch.Record
				}
				if ch.Version == r.Version {
					fields["hash"] = r.Hash
					if docs[r.ID] != "" {
						fields["document"] = docs[r.ID]
					}
				}
				out = append(out, Entity{Blueprint: bp, Key: fmt.Sprintf("%s@v%d", r.ID, ch.Version), Title: fmt.Sprintf("%s v%d", r.Title, ch.Version), Fields: fields})
			}
		}
	}
	return out
}

// BuildRubricCards shapes one scorecard per rubric scored, on the
// assessment blueprint, scoped to the rubric's assessments, with one level
// and a rule per criterion, judged by the assessment's checks.
func BuildRubricCards(c *RubricCards, assessment string, snap *board.Snapshot) map[string]Scorecard {
	out := map[string]Scorecard{}
	if c == nil || assessment == "" {
		return out
	}
	for _, r := range snap.Rubrics {
		rules := make([]ScorecardRule, 0, len(r.Criteria()))
		for _, k := range r.Criteria() {
			rules = append(rules, ScorecardRule{ID: ScorecardRuleID(k.ID), Title: k.Title, Description: strings.TrimSpace(k.Why), Fix: strings.TrimSpace(k.Action), Judged: Judged{Field: "checks", Check: k.ID}})
		}
		out[c.idOf(r.ID)] = Scorecard{
			Title:       r.Title,
			Description: fmt.Sprintf("Each criterion of rubric %s v%d, scored by trellis: met passes, partial and missing fail, a measure no source could read (unknown) or one the rubric leaves unread (not_read) holds it below the level, and one with nothing in its scope (not_applicable) is left out.", r.ID, r.Version),
			Levels:      []ScorecardLevel{{Name: "Met"}},
			Blueprints:  map[string]ScorecardPart{assessment: {Where: ScorecardFilter{Field: "rubric", Op: "eq", Value: r.ID}, Rules: map[string][]ScorecardRule{"Met": rules}}},
		}
	}
	return out
}

// putRubricCards puts each rubric scorecard whose body moved, as
// putScorecards does the packs'.
func (s *Sink) putRubricCards(ctx context.Context, snap *board.Snapshot) error {
	if s.rubricCards == nil {
		return nil
	}
	var errs []error
	cards := BuildRubricCards(s.rubricCards, s.names[roleAssessment], snap)
	ids := make([]string, 0, len(cards))
	for id := range cards {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		card := cards[id]
		body, err := json.Marshal(card)
		if err != nil {
			errs = append(errs, fmt.Errorf("orrery scorecard %s: %w", id, err))
			continue
		}
		sum := sha256.Sum256(body)
		hash := hex.EncodeToString(sum[:])
		if s.put[id] == hash {
			continue
		}
		if err := s.client.PutScorecard(ctx, id, json.RawMessage(body)); err != nil {
			var se *StatusError
			if errors.As(err, &se) && se.Code == http.StatusForbidden {
				if !s.refused[id] {
					s.refused[id] = true
					s.log.WarnContext(ctx, "orrery refused the scorecard: an admin must give trellis's source the scorecards grant", "scorecard", id, "error", err)
				}
				errs = append(errs, fmt.Errorf("orrery refused scorecard %s: trellis's source lacks the scorecards grant", id))
				continue
			}
			s.log.ErrorContext(ctx, "orrery scorecard put failed", "scorecard", id, "error", err)
			errs = append(errs, fmt.Errorf("orrery scorecard %s: %w", id, err))
			continue
		}
		s.put[id] = hash
		delete(s.refused, id)
		s.log.InfoContext(ctx, "orrery rubric scorecard put", "scorecard", id)
	}
	return errors.Join(errs...)
}
