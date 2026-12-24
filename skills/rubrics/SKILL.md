---
name: rubrics
description: Write, change, pin, publish, and read an estate's rubric in trellis, the one weighted daily score of how well the estate meets its own written standard, and an aggregate rubric that scores the whole platform from other rubrics' scores. Use when asked for a score, a scorecard, a maturity or readiness rating, or a grade of the platform against its standard; when writing or changing a rubric file, its criteria, weights, bands, or cases; when splitting a rubric into one per pillar, or weighing several rubrics into one score; when an edition should pin a rubric; when a rubric's document is out of date (the rubrics pack's rubric.document finding); or when asked what moved in the score, why, or what to do next.
---

# Rubrics

A rubric is one weighted score of an estate against its own written
standard. trellis scores it on every refresh from the verdicts it already
gave: it never judges a fact again. A score has a total, a score per
category, an evidence share (how much of it could be read), the day's
diff with the cause of each move, and the ranked actions with what-ifs.

trellis's `README.md` is the reference: its section Rubrics holds the
format with a full example, the five measures, the cases, the pin, the
diff's causes, the sink's four roles, the API, and aggregates. Read the part you need
there; this skill is how to work with one.

## Before you write one

1. A rubric reads verdicts, so what it measures must already be judged.
   For each criterion, find the pack and rule, the tiered pack, the set
   of lines, the kind of subject every pack judges, or the catalog's
   saved query that answers it. If nothing
   judges it yet, the work is a rule in a pack first (with its three
   fixtures), never a measure that guesses.
2. Find the estate's standard: the lines the rubric scores against, and
   the records behind them. A criterion's `refs` cite them.
3. Name the subject the score is about (`subject: {kind, key}`, as the
   judge keys it, such as an organization) and its owner.

## Writing it

- The file is `<packs.dir>/rubrics/<id>.yaml`, its cases
  `<packs.dir>/rubrics/testdata/<id>.yaml`.
- Category weights add up to `max`; each category's criteria's points add
  up to its weight. A criterion's id is its name across versions: keep it
  when it is measured another way, so the diff can say the rubric moved it.
- Each criterion has exactly one measure (`rules`, `tier`, `coverage`,
  `query`, or `subjects`), a `met` band and, when partial credit makes
  sense, a `partial` band that `earns` a share below 1.
- A `coverage` measure reads the lines of `edition` or a built-in set:
  all of them, those of one `area`, or exactly the lines `refs` names
  (`coverage: { lines: edition, refs: [PLAT-2005, PLAT-2048] }`). Use
  `refs` when a category is a document of the standard, not an area, and
  name every line the document lists, positions or not: a line the set
  does not hold fails, as a line no rule checks. Never `refs` and `area`
  together.
- A `subjects` measure asks whether each subject of one kind is built
  right across every pillar: the share that passes every counted rule
  of every pack that judges the kind, the packs sources bring (Azure
  Policy, Advisor, Defender, the resiliency library) included, with no
  data as not passing
  (`subjects: { kind: azure_resource, in: { pack: azure, scope: production } }`).
  `in` is optional and names one pack's scope. Use it in place of a
  `rules` measure that would have to list every rule, and in place of a
  saved query that sums verdicts in the catalog. Its `rules` in a reading
  are the rules holding a covered subject back.
- `action` is one sentence a person can do that meets it. `effort` is S,
  M, or L. These rank the actions, so write them as you would a ticket.
- Every version has a change-log entry: its day, what moved, and the
  record that decided it.
- Write a failing, a passing, and a no-data case for every criterion. A
  failing case must not meet the bands; a no-data case is `{}`.

Then run, from the repository that holds the packs folder:

```bash
trellis test -packs-dir <packs.dir>
```

It names every problem: a weight that does not add up, a measure naming a
rule, scope, tier, or set the board does not judge, or a case that gives
the wrong state. Fix each and run it again until it prints 0 problems.
Lines it prints as `left to install` are not problems: an edition's
lines, a source's pack, and a kind only a source's pack judges are
known only to an install, which holds the
rubric to them.

## An aggregate: one score from several rubrics

When an estate scores each pillar (identity, network, data, and so on)
with a rubric of its own, one aggregate rubric scores the whole platform
from theirs. It names `parts` in place of `categories`:

```yaml
rubric: estate
title: The whole platform
version: 1
better: higher
max: 100                     # the parts' weights add up to it
subject: { kind: organization, key: acme }
document: acme/estate-rubric
parts:
  - { rubric: platform, weight: 50, about: Why it weighs what it does. }
  - { rubric: security-posture, weight: 30 }   # lower is better: flipped
  - { rubric: api-design, weight: 20 }
changes:
  - { version: 1, date: 2026-12-23, what: The first version. }
```

- A part earns its weight times its score over its max, in proportion,
  never banded: 63 of 100 at weight 50 earns 31.5. A part whose `better`
  is lower earns its weight times the share of its max it did not lose,
  so parts of both ways mix.
- A part that is not scored (switched off, or not in `packs.rubrics`) is
  unknown: it earns nothing, and the evidence is the parts' evidence,
  weighed by their weights.
- Its categories are its parts; its criteria are the parts' criteria,
  named `part/criterion`, with their points scaled in. Its diff is the
  parts' moves, by the same causes; a new version of a part, or a new
  weight, is a `rubric` move. Its actions are the parts' actions, ranked
  across every part.
- Every part must be a rubric in the same folder, and parts never come
  back to the aggregate. Its cases are parts' totals and the total each
  gives, never criteria:

```yaml
# rubrics/testdata/estate.yaml
cases:
  - name: every part at its best
    parts: { platform: 100, security-posture: 0, api-design: 10 }
    total: 100
  - name: api design not scored          # a part left out is not scored
    parts: { platform: 80, security-posture: 20 }
    total: 40
    evidence: 80
```

- An edition that pins the aggregate pins every part too, on or off; an
  install refuses it otherwise. A part pinned off reads unknown.
- `trellis rubric render` of an aggregate writes `index.md` (how it is
  scored, each part with its weight and a link to the part's document)
  and `changes.md`. Render and publish each part's own document too.
- Change a part and the aggregate's file stays the same: re-pin the part
  only. Change a weight and raise the aggregate's version.

## Changing it

Raise `version` by one and add its change-log entry, newest first. Any
change to the file changes its hash, so the edition must pin it again.

## Pinning it

With a standard, an edition scores only the rubrics it pins:

```bash
trellis rubric pin <packs.dir>/rubrics/<id>.yaml
```

prints the pin: the rubric's id as `pack`, its version, its hash, origin
`estate`, and `on`. Put it in the edition's packs. An install refuses the
whole edition when a pin's version or hash does not match the file, the
cases fail, or a measure names what the edition does not judge; the
edition in force stays. With no standard, every rubric in the folder is
scored, or only those `packs.rubrics` names; a pipeline's `trellis once`
on the board's folder sets `packs.rubrics: []`, or names the ones its
sources can read.

## Publishing its document

A rubric with `document` (a Vantage `workspace/document`) is published
there, and the built-in rule `rubric.document` fails while the document
carries another version:

```bash
trellis rubric render -out <folder> [-config <settings.yaml>] <packs.dir>/rubrics/<id>.yaml
```

With `-config` naming the board's settings, a coverage criterion's page
lists its lines as the edition holds them, and marks each named line the
edition does not hold.

writes `index.md`, a page per category, and `changes.md`, each marked with
the rubric's version. Put the pages in the document, with a doc view that
names them, and sync it. Never edit the pages by hand: they say they are
generated, and the next render replaces them.

## Reading a score

- On the board, the Scores view.
- As JSON, `GET /v1/rubrics` and `GET /v1/rubrics/{id}` (with `/score`,
  `/diff`, `/actions`, and `/history?days=`), behind the sign-in on the
  session port or with a caller's token on the machine door.
- In the catalog, the assessment, its categories, and its criteria, when
  the estate's sink names those roles, and the rubric's scorecard.

For an aggregate, name the part of each move and action (its
`category`, and `part`, the part rubric's version), and give a part's
own score from its category's `part`.

When you say what moved, give each move's cause: `estate` (subjects now
fail or no longer do; name them), `evidence` (only what could be read
changed; say which source), or `rubric` (the new version measures it
another way). A score whose evidence is low says so before its total.

When you say what to do next, give the ranked actions as the API ranks
them, each with its gain and what-if, and the top five's together. Never
rank them yourself.
