---
name: rubrics
description: Write, change, pin, publish, and read an estate's rubric in trellis, the one weighted daily score of how well the estate meets its own written standard. Use when asked for a score, a scorecard, a maturity or readiness rating, or a grade of the platform against its standard; when writing or changing a rubric file, its criteria, weights, bands, or cases; when an edition should pin a rubric; when a rubric's document is out of date (the rubrics pack's rubric.document finding); or when asked what moved in the score, why, or what to do next.
---

# Rubrics

A rubric is one weighted score of an estate against its own written
standard. trellis scores it on every refresh from the verdicts it already
gave: it never judges a fact again. A score has a total, a score per
category, an evidence share (how much of it could be read), the day's
diff with the cause of each move, and the ranked actions with what-ifs.

trellis's `README.md` is the reference: its section Rubrics holds the
format with a full example, the four measures, the cases, the pin, the
diff's causes, the sink's four roles, and the API. Read the part you need
there; this skill is how to work with one.

## Before you write one

1. A rubric reads verdicts, so what it measures must already be judged.
   For each criterion, find the pack and rule, the tiered pack, the set
   of lines, or the catalog's saved query that answers it. If nothing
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
- Each criterion has exactly one measure (`rules`, `tier`, `coverage`, or
  `query`), a `met` band and, when partial credit makes sense, a
  `partial` band that `earns` a share below 1.
- A `coverage` measure reads the lines of `edition` or a built-in set:
  all of them, those of one `area`, or exactly the lines `refs` names
  (`coverage: { lines: edition, refs: [PLAT-2005, PLAT-2048] }`). Use
  `refs` when a category is a document of the standard, not an area, and
  name every line the document lists, positions or not: a line the set
  does not hold fails, as a line no rule checks. Never `refs` and `area`
  together.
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
lines and a source's pack are known only to an install, which holds the
rubric to them.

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

When you say what moved, give each move's cause: `estate` (subjects now
fail or no longer do; name them), `evidence` (only what could be read
changed; say which source), or `rubric` (the new version measures it
another way). A score whose evidence is low says so before its total.

When you say what to do next, give the ranked actions as the API ranks
them, each with its gain and what-if, and the top five's together. Never
rank them yourself.
