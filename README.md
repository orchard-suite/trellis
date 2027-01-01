# trellis

One judge over an estate's standards. A standard is a pack of rules, kept
as data. trellis reads what the estate's catalog, cluster, registry, forge,
vault, and telemetry stores already know. It judges every subject in a
rule's scope against every rule of the packs switched on, and gives one
verdict per subject, per pack, per kind, per platform pillar, per owner,
and for the estate. Every finding carries the detail, the queries behind
it, how old its facts are, the rule of the platform standard it enforces,
a one-line fix, who owns it, and when it is due. A waiver sets a finding
aside, with a reason, an owner, and a category, until it ends. An estate
that keeps its standard in a Vantage hub gets its packs from the standard's
edition, by version and hash, and its exceptions from the hub alone
([The standard](#the-standard)).

Four positions set it apart from scorecards and policy engines:

- **No data is never a pass.** Every rule answers pass, fail, n/a, or no
  data, and every fact keeps the source that read it and when. A source
  that cannot read leaves its last facts in place while they are younger
  than its `max_age`, marked carried; after that its rules say no data,
  with why. A finding never vanishes because a scanner timed out.
- **A standard is tested code.** Rules are CEL in files, every rule ships a
  failing, a passing, and a no-data fixture, and a rule that reads a fact
  no configured source writes is named at start and on the board.
- **One judge everywhere.** The board, a one-off pass, and a pipeline's
  `check` load the same packs and the same tuning, so they cannot disagree.
- **Findings are work, not a score.** Each open finding has an owner, a
  deadline from the estate's policy, and a history; what changed since the
  last pass goes out as events a sink routes to whoever owns it. A rule can
  be announced before it counts, and a waiver has a category, a limit, and
  a warning before it ends.

The same judge runs in three places with the same packs, so they cannot
disagree: the board on a schedule, `trellis once` by hand, and `trellis
check` in a repository's pipeline. The gate judges one change a runner
hands in, with gate packs of its own, and answers who must look first
([The judge](#the-judge)).

| Command | What it does |
|---|---|
| `trellis serve -config config.yaml` | The board: every pack the standard's edition (or, with no standard, the config) switches on, judged every `refresh`, at `/` with JSON under `/v1/`, and the open findings written to the catalog. |
| `trellis once -config config.yaml [-packs-dir drafts/]` | One pass, printed. `-packs-dir` tries packs on the real estate before they are switched on. |
| `trellis check [-dir .] [-packs build,interfaces] [-fail-on high] [-waivers file] [-standard URL -scope id]` | Judges a repository checkout: its tree, the APIs its `orrery.yaml` offers with what changed since the latest release tag, and, given a declaration and the stores, its telemetry. With `-standard`, the packs are the scope's edition and the hub's exceptions are the only ones that count. Exits 1 on a finding at or over `-fail-on`. |
| `trellis refresh [-control 127.0.0.1:8082] [-timeout 20m]` | Asks the running board for a pass now, waits for it and its sends, and prints how each source read and each sink took it. Exits 1 when one failed. |
| `trellis judge [-machine 127.0.0.1:8081] [-token-file file] [statement.json]` | Hands one change statement, from the file or stdin, to the running board's judge on its machine door, as a caller with its token (`$TRELLIS_TOKEN` or `-token-file`), and prints the answer: the route, its reasons, and each draft's. Exits 1 when the statement is refused. |
| `trellis replay -config config.yaml -pack id [-packs-dir drafts/] [-since 30d]` | Judges a gate pack over the past changes Annals keeps, joined to what each did, and prints how many it would have asked of people and how many it would have passed that then did harm. Exits 1 on a miss. |
| `trellis test [-packs-dir packs]` | Holds an estate's packs to their fixtures before they are switched on: a failing, a passing, and a no-data case for every rule, and its rubrics to theirs, one of each for every criterion. |
| `trellis rubric render [-out dir] [-config file] rubric.yaml` | Writes a rubric's document as Markdown pages and prints their paths: how scoring works, a page per category, and the change log, each marked with the rubric's version. A coverage criterion lists its lines, as the built-in sets hold them and, with `-config` naming a standard, as the edition does. [Rubrics](#rubrics) |
| `trellis rubric pin rubric.yaml` | Prints the pin an edition takes for a rubric: its id, version, and hash. |
| `trellis sets [-json]` | trellis's built-in sets: each line with the rules that check it, and each pack pinned by version and hash with the parameters it offers, as an estate adopts them into its standard. |
| `trellis schema` | The JSON Schema of a telemetry declaration. |

This repository is also an agent plugin, `trellis`: its skill
[`rubrics`](skills/rubrics/SKILL.md) is how an agent writes, pins,
publishes, and reads a rubric.

## How it is built

```
sources ──> estate ──> judge(packs) ──> evaluation ──> sinks, board, metrics
```

- **Subjects and facts.** A subject is a kind, a key, named facts, and
  links to other subjects. The kind is an open name (`repository`,
  `image`, `api`, or one a source brings), and a fact is plain JSON data a
  source wrote (`repo`, `scan`, `signing`, `forge`, `pods`, `definition`,
  `telemetry`), stamped with the source's name and when it read it.
  Nothing below the sources knows a kind or a source by name.
- **Sources** read one place each and add subjects, facts, links, or
  waivers. They measure; they never judge. Each source package registers
  its own type and settings, so a new source touches nothing else. Which
  run, in what order, and with what settings is the config file.
- **Packs** are YAML files. A rule names the kind it judges, the platform
  standard rule it enforces, its pillar, its scope, the facts it needs,
  when it does not apply, its check in [CEL](https://cel.dev), the words a
  person reads, and the fix. The built-in packs live in `packs/`; an estate
  adds its own in `packs.dir`, and one with a built-in pack's id replaces
  it. The folder's `tuning.yaml` sets the estate's params and scopes. A
  source that reads another policy engine may bring a pack of that
  engine's rules each pass (`azure_policy`, `azure_advisor`,
  `azure_defender`, and `azure_aprl` do): the board judges with it
  beside the estate's, and its rules pass the engine's verdict through.
- **The judge** answers each rule for each subject: pass, fail, n/a, or no
  data. No data never counts as pass. A subject is red when a critical rule
  fails, amber when another fails, green when every rule with data passes,
  and grey when none had data; one no rule applies to is in no count.
  Packs, kinds, pillars, owners, and the estate roll their subjects up by
  the estate's `rollup`: the worst of them, or, by share, red for any
  critical finding and otherwise by the percent that are green.
- **Rubrics** are YAML files beside the packs. Each is one weighted score
  read from the judge's verdicts, never a second judge: categories of
  criteria, each worth points, measured, banded, and paired with the one
  action that meets it. Each pass scores every rubric, keeps one score a
  day, and says what moved and what to do next. [Rubrics](#rubrics)
- **Sinks** write the result out: the Orrery adapter writes open findings
  to the catalog, which shows and scores them but never judges, and the
  webhook posts each pass with what changed, each change with its owner.

## Packs

| Pack | Judges | Rules |
|---|---|---|
| `security` | the cluster, repositories, images, workloads, hosts, secrets; tiers `baseline` (every critical and high rule) and `hardened` | branch protection and CI on maintained repositories (pushed within `active_days`, or running something), but no CI asked of a private one nothing consumes; open security alerts on live ones; known-exploited, critical, likely-exploited, and fixable CVEs; signatures and SBOM attestations; images tagged `latest` or from an unlisted registry; root, privileged, and host-namespace pods, save the cluster's own software an estate names one by one in `node_software`; missing limits and NetworkPolicies; failed cluster policies; silent and unpatched hosts; secrets that never rotate, and (from 7 December 2026) secrets whose content type names no kind from `secret_types` |
| `telemetry` | services with a declaration | the telemetry standard's probes, below |
| `build` | repositories built from: not archived, a fork, or empty | an `AGENTS.md` at the root, no `CLAUDE.md` anywhere, and an `orrery.yaml` beside every app the estate runs from it |
| `delivery` | repositories built from, and the private ones among them; announced until 22 November 2026 | a private repository's pipeline builds no desktop or mobile app (a macOS, Windows, or iOS runner, an app build step, or an app-shipping action), and runs only when something consumes it: the estate runs what it builds, it is versioned, or it deploys a site. A repository that builds something has a root Makefile, a target named for each app's platform (`mac`, `ios`, `android`, `windows`), and a default target that builds: the first platform in `platform_order` it has, or a target that runs it, and otherwise not a check or tidy (`not_builds`) |
| `catalog` | the apps and programs a catalog holds, but not one planned or retired; tiers `described`, `owned`, and `operable` | an app has a description and a repository; an owner, a tier and a lifecycle, and something discovered that runs it; a runbook, documentation, and operator notes. A program has a description, a team, and something in it |
| `features` | the features an estate's repositories declare, and the programs that hold them; tier `explained` | a released feature has a page in its program's guide, judged only where the program keeps one, and a program that builds features keeps a guide. Which page fell behind is the guide's own to say |
| `access` | an Orrery hub's own access rules, read with `posture: true`, and the grants and applications a catalog holds; tiers `hub`, `hygiene`, and `reviewed`, the last two judged once named in `access_tiers` | `hub`: blueprints reviewed for access within `review_days` of landing, and again when fields come after a review; no field named like money (`money_fields`) left open; no field nobody but an admin sees; every audience lets someone in and names only people the hub knows; no access token holding the admin role. `hygiene`: no grant to an account that is gone or disabled; no role in `admin_roles` held by a user directly, only through a group (n/a while the list is empty); a guest's grant flagged. `reviewed`: an application someone holds a grant to has an access review within `access_review_days` (365) |
| `alerts` | every alerting rule a Prometheus has loaded, read by the `alertrules` source; tier `sound` | every selector the rule needs selects something that exists: its metric had a series in the lookback, and no matcher on a label in `place_labels` (where a series comes from, such as `job` or `namespace`) selects nothing of it, while a filter on another label, such as `outcome="failed"`, may simply not have happened, and a selector on the right of `unless` only takes away; its alerts carry one of `workload_labels`, from the rule's own labels or the labels its query keeps; and a wait of `long_wait_seconds` (12 hours) or more is not on alerts that may carry a `moving_labels` label (`node`, `pod`), which changes at every move and restarts the wait |
| `graft` | a request desk's program file, the hub action each of its lanes is, and the hub runner each runner name is, read by the `graft` source; tiers `declared` and `granted` | `declared`, from the program file alone: no lane for outside reporters ships a small fix or passes a protected path; the production and nonproduction runner of one name are two runners; every repository protects a path beyond `graft.yaml`; `limits.small_fix_lines` is at most `max_small_fix_lines` (400) and `limits.spend_usd` at most `max_spend_usd` (25); `trusted` is off, or waived on purpose; `hours.schedule` is set when a lane lands without review. `granted`, from the hub: every lane has its action; no lane action is open to everyone, or has a rule that names no people and no ownership; every lane action has an access rule; no lane carries the `data` tier; the lowest lane and an outside lane carry no tier; no rule of a protected lane lets a plan through with `approval: false`; every runner exists with a `serves` rule, whose `on` is set, whose `sources` name a source (one of `desk_sources` when set), and whose `tiers` are not empty; a runner that serves `read` does not serve `act`; no runner serves `data` unless `data_runners` is on |
| `interfaces` | the HTTP APIs services built here offer; tiers `defined` and `shaped` | a definition named in the catalog and readable, routes under a major version, a declared sign-in on every operation, one documented error shape, a unique `operationId` and a summary on every operation; in `check`, no change that breaks a caller since the latest release |
| `rubrics` | each rubric the board scores whose document is in Vantage, read by the standard's reader; tier `synced` | the rubric's document carries the version the edition pins: the marker `trellis rubric render` writes. [Rubrics](#rubrics) |

### A rule

```yaml
- id: image.cve-kev
  title: Runs a known-exploited CVE
  aim: Runs no known-exploited CVE           # optional: the requirement as met
  kind: image
  severity: critical
  standard: vulnerability-exposure-in-the-catalog-count-everything-make-
  pillar: platform/security
  scope: running_image                       # optional: one of the pack's scopes
  skip: [{ if: ..., because: ... }]          # n/a when one holds
  needs: { scan.cve_kev: the image was not scanned }   # no data without it
  unknown: [{ if: ..., explain: '"..."' }]   # no data when one holds
  check: scan.cve_kev == 0                   # passes when true
  detail: plural(scan.cve_kev, "CVE", "CVEs") + " in CISA's KEV catalog"
  evidence: ...                              # optional: a list of {source, query, got}
  fix: Rebuild on a base image that fixes the CVE.
  stages: [board, check]                     # optional; both by default
  status: draft                              # optional: tried, never counted
  from: 2026-12-01T00:00:00Z                 # optional: announced until then
  controls: ["soc2:CC6.1", "iso27001:A.8.9"] # optional: outside frameworks' controls it covers
  tier: baseline                             # optional: one of the pack's tiers
```

A pack file holds `pack`, `title`, `about`, `version`, `family`
(`security` or `platform`, which sets the catalog list its findings go
to, or `gate`, a pack that routes changes: [The judge](#the-judge)), `status` (`active`, or `draft`: judged and shown, never counted,
written, or alerted on), `params` (defaults the estate overrides), `scopes` (named CEL filters a
rule holds in), `tiers` (its levels, lowest first, such as `[baseline,
hardened]`; every rule then names one), and `rules`.

A rule's `aim` is the requirement as met, in positive words, for a check
mark beside it: the title "Virtual machine has no Azure Backup" has the aim
"Virtual machine has Azure Backup". It changes nothing that is judged.
Every built-in rule has one; an estate's own pack may leave it out, and a
consumer then shows the `title`.

A scope is defined once and named by the rules it bounds, so a pass rate
divides only by what the standard means to judge: a subject outside a
rule's scope is n/a and in no count. A scope reads facts like a check; one
it cannot read leaves the rule at no data, never in or out. An estate
redefines a scope in its `tuning.yaml`.

A rule's `status: draft` tries it on the real estate without counting it;
a rule with `from` is announced until that day: judged and shown with the
day it counts from, in no level, written to no catalog, and a warning in a
pipeline. A draft pack makes every rule in it a draft. A
subject reaches a tier when no rule of that tier or a lower one fails or
lacks data, and the board counts each pack's subjects by the tier they
reached. A finding carries its rule's controls and tier into the catalog,
so a scorecard there can level by tier and a report can group by control. Expressions see each fact by name, `subject`, `params`, and `now`,
with CEL's string, list, set, and optional-field extensions
(`azure.?tags.?env.orValue("")`), `plural(n, one, many)`, and
`days_since(time, now)`. `linked` holds the facts of every subject linked
to this one, by kind, either way: `linked.workload[0].workload.namespace`.
trellis reads each rule's expressions for the facts they name, so every
answer carries `as_of`, when the oldest of them was read, and whether one
was carried. `packs/testdata/` gives every built-in rule a
failing, a passing, and a no-data subject, one file per pack, and a test
holds every rule to them. An estate does the same for its own packs with
`trellis test`, which reads every file in `testdata/` beside them and
judges with the folder's tuning. A case's `linked` key holds the subjects
linked to it, by kind. `params`, by pack, lay values over the tuning for
every case, such as a list a rule is n/a without:

```yaml
now: 2026-11-04T00:00:00Z
params:
  access: { access_tiers: [hygiene, reviewed], admin_roles: [Admin] }
rules:
  storage_account.tls:
    fail: { azure: { minimumTlsVersion: TLS1_0 } }
    pass: { azure: { minimumTlsVersion: TLS1_2 } }
    nodata: { azure: {} }
```

### The access pack

The `hub` tier judges an Orrery hub's own access rules and is always on.
The `hygiene` tier judges each grant a catalog holds (`access_grant`), and
the `reviewed` tier each application someone holds a grant to, or one
marked `access_review` for a system no pusher reads yet (`application`); the standard mappings read both from Entra's lists and
`it_access_review`. Both wait until the estate names them in its
`tuning.yaml`, with its admin roles in each system's own words:

```yaml
params:
  access:
    access_tiers: [hygiene, reviewed]   # either, or both
    admin_roles: [Admin, Owner]         # empty: the admin rule is n/a
    access_review_days: 365             # the default
```

A system with no grants in the catalog gives these rules nothing to judge.
An application whose reviews cannot be read says no data, never pass.

### The graft pack

A request desk takes a person's report and lets agents plan, build, and
land the change. Its safety is configuration in three places, and the
`graft` source reads all three: the desk's program file, the hub action
each lane is (`graft_<program>_<lane>`), and the `serves` rule of each
hub runner the file names. The `declared` tier judges the file alone. The
`granted` tier judges what the hub grants, and says no data, never pass,
while the hub cannot be read.

```yaml
params:
  graft:
    max_small_fix_lines: 400      # the default
    max_spend_usd: 25             # the default
    data_runners: false           # true: a runner may serve the data tier
    desk_sources: [desk-tools]    # the desk's own hub source; empty: any named source passes
```

A program marked `trusted` is a low finding that says what it means: the
sandbox holds a read-only cloud key that reads both environment tiers. An
estate that chose it waives the finding, with an owner and an end. Which
lanes land through review and which may change a protected path are facts
on the program (`review_lanes`, `protected_lanes`), not findings: a program
with no protected lane changes no protected path through the desk.

### The interfaces pack

Each API a service built here offers names its machine-readable definition
with `spec` in the service's `orrery.yaml`: a path from the repository's
root, or a full URL. The definition lives with the code, generated from it with a test
that fails while it is stale. trellis holds no copy: the `definitions`
source reads it from its link every pass, and `check` reads it from the
checkout and compares it with the same file at the latest release tag. A
breaking change is an operation gone, a parameter or a body now required, a
body field now required, or a field a success response no longer returns.
Retiring a whole major version once a newer one ships beside it is not one.
An MCP server and a web page are n/a, and a definition in another language
than OpenAPI is no data for the shape rules.

A catalog that reads its APIs from a gateway often holds each API's
definition itself, with no link a fetcher can reach. The estate's mapping
hands that document over as the `api` fact's `definition`: an object, or a
string of JSON or YAML. The `definitions` source parses it as it parses a
fetched one, and the rules judge it the same way:

```yaml
- kind: api
  blueprint: gateway_api
  fact: api
  fields:
    kind: entity.fields.?protocol.orValue(null)
    spec: entity.fields.?spec.orValue("")
    definition: entity.fields.?openapi.orValue(null)
```

When an API has both, the link wins. The link is the file kept with the
code, which `check` reads from the checkout and compares across releases,
so the board and the pipeline judge the same document; the inline copy is
what a gateway serves of it.

### The telemetry pack

One short declaration per service says what it is:

```yaml
service: myapp              # also OTEL_SERVICE_NAME and the Prometheus job
title: MyApp
namespace: myapps
app: myapp                  # the pods' app label, when not named after the service
container: myapp            # when not named after the app label
host: myapp.example.org
routes: [/healthz, "/api/items/{id}"]
page: true                  # a page that reports browser telemetry as myapp-web
runtime: node               # go | node | rust | python
edge: both                  # traefik | cloudflare | both
public: false               # a public page reports one view per load
max_label_values: 50
catalog_gauges: [myapp_field_value]  # one series per catalog value, on purpose
```

The `telemetry` source measures what the stores hold for each declared
service and writes the measurements, with the queries behind them, as the
service's `telemetry` fact; the pack's rules judge them. A store that
cannot be read for one measurement leaves it with an `error`, which its
rule reads as no data; when no store answers at all, the source misses
the fact and the board carries the last one.
How the estate's stores name things is the source's `labels` setting:
`job`, `logs`, and `browser` default to OpenTelemetry's and the Kubernetes
log collector's usual names, and fill `{service}`, `{namespace}`, `{app}`,
`{container}`, `{host}`, `{host_dashed}`, and `{web}` from the declaration; the edge's access log (`edge_access`,
`edge_path`, `edge_method`, `edge_status`, `browser_agent`), its router
counter (`router`), and the public view beacon (`view_beacon`) are the
estate's own, and the probes that need them answer that the edge is not
configured until they are set. `lookback` (30 days, `720h`) is how far back
a service with no log line in the window has its stream looked for; keep it
within the log store's retention and its longest query.

| Measurement | What it holds | The rule passes when |
|---|---|---|
| `build_info` | series, versions, unversioned | `<service>_build_info` is there with a `version` label. |
| `http_duration` | reported, routes, unlabelled, declared, edge_hits | Durations carry `http_route`, and every declared route the edge served in the window appears. |
| `process_cpu`, `process_memory` | series and the states or kinds seen | The process's CPU time by state and memory by kind are reported. |
| `event_loop` | the series missing | Node only: event loop delay p99 and max are there. |
| `logs`, `trace_ids` | a sample of recent lines and what each lacks; with no line in the window, `seen`: the streams the selector matched over `lookback` | Lines are JSON with `timestamp`, `level`, and `msg`, and carry `trace_id`. A window with no line is no data, unless the selector matched no stream over the lookback, which fails: the declaration names the wrong labels. |
| `cardinality` | the widest labels, and apart from them the labels of the `catalog_gauges` | No label has more than `max_label_values` values, on any metric but the catalog gauges, which the detail and the evidence name. |
| `edge_router` | configured, routers | Traefik edge: a router serves the host. |
| `page_loads`, `edge_views` | configured, loads, views | Public only: view reports reached the edge. |
| `browser_logs`, `browser_trace` | lines, joined traces | Page only: browser lines exist, and a trace spans browser and server. |

The browser and view rules are n/a in a window when no browser loaded a
page of the host through the edge.

## Sources

| Type | Reads | Writes |
|---|---|---|
| `orrery` | An Orrery hub, through the estate's mappings, and the saved queries `queries` names | whatever its mappings make: subjects of any kind with the facts they compute, and the waivers; one `saved_query` subject per query, keyed by its id, with `query`: `count`, the rows it matched, `first`, its first row by column id, and `truncated` |
| `kubernetes` | The cluster API, read-only, and the policy engine's PolicyReports; with `access: true`, its roles and role bindings too | the cluster (`cluster`) and each workload's pods (`workload`, `pods`); with `access`, one `principal` per subject a binding names (key `<cluster>/<kind>/<namespace>/<name>`), with `principal` (`system: kubernetes`) and `cluster_access`: its kind, namespace, and name, its namespace's labels and annotations, the names the cluster's impersonation rules give a user (`aliases`), every user extra those rules let a proxy claim for it, by key (`extras`, such as `principalid`), the users it may act as by impersonating them (`acts_as`, by those names where given), and each rule that changes something outside its own namespace (`writes`: the verbs that change, groups, resources, resource names, the namespace or `*`, the binding and the role, and the binding's labels and annotations, which say what made it). A cluster that refuses the read is a gap |
| `azure_access` | Every role assignment Resource Graph lists over `subscriptions` or `management_groups`, each role's actions from the management API by id, and each managed identity's name, as the pod's workload identity, which needs Reader | one `principal` per assigned principal (key `azure/<principal id>`), with `principal` (`system: azure`) and `cloud_access`: its id, type, managed identity name, and each grant's role, scope, actions, and `writes`, the actions that change something there (not a read, not a notAction, and of the scope's own provider at a resource's scope) |
| `cloudflare_access` | Every API token a Cloudflare `account` owns, with a `token` that holds Account API Tokens Read: names and policies, never a value | one `principal` per token (key `cloudflare/<token id>`), with `principal` (`system: cloudflare`) and `edge_access`: its name, status, the permission groups its allow policies give, and `writes`, those that do not only read. A token that cannot list tokens is a gap |
| `signing` | The registry, through sigstore | each image's `signing`: a keyless signature by the trusted identity, and an SBOM attestation |
| `github` | Each repository on GitHub: its visibility, its tree on the default branch, and its build files, each fetched once by its hash | `forge` (`private`, `empty`, `files`) and `build` |
| `definitions` | Each API's definition at its link (`api.spec`), or held inline by the catalog (`api.definition`) when it names no link | `definition`: its `format`, why it could not be read (`error`), and for OpenAPI the facts the shape rules judge (`openapi`) |
| `telemetry` | Declarations, then Prometheus, Loki, and Tempo | services with `telemetry` |
| `alertrules` | A Prometheus's loaded alerting rules (`prometheus`), and for each series selector their queries use, its series over `lookback` (7 days) | one `alert_rule` subject per rule with `alert`: its name, group, file, query, wait (`for_seconds`) and own labels; each selector with its series, whether it is `optional` (only on the right of `unless`), and when it selected nothing, its metric's series and each matcher's alone; and the labels every alert it raises carries (`keeps`) and that some may carry (`may_keep`), worked out from the query and the labels each selector's series carry |
| `graft` | A request desk's program file, at a path or an address (`program_file`), and the catalog hub (`hub`, `token`) for the lanes and runners it names. The token needs `posture.read`, which lists every action, and must see the blueprint the lane actions run on | the program (`graft_program`: `trusted`, its lanes by flag, `small_fix_lines`, `spend_usd`, `hours_schedule`, each as the file says and zero or empty when left out), each repository (`graft_repository`: its `protected` paths beyond `graft.yaml`), each lane (`graft_lane` from the file, and `lane_action` from the hub: whether it `exists`, `everyone`, the count of `grants` and `audiences`, `home`, `approval`, each rule's `who`, `owns`, `where`, and `approval` as `none`, `other`, or `self`, and its `tiers`), and each runner a name has in a tier (`graft_runner`: its `id` and its `twin` in the other tier, and `runner_source` from the hub: whether it `exists` and `serves`, with the rule's `tiers`, `sources`, and `on`) |
| `keyvault` | An Azure Key Vault, as the pod's workload identity, which needs Key Vault Reader: names and dates, never a value | secrets with `secret`: when each last changed, its content type, and that type's kind (`type`, the words before a colon) |
| `azure_graph` | Azure Resource Graph queries, as the pod's workload identity, over `subscriptions` or `management_groups` | each query's rows as subjects of its kind, with the row as a fact (`azure` unless named) |
| `azure_policy` | Azure Policy, as the pod's workload identity: its compliance states, assignments, and exemptions from Resource Graph over `management_groups`, and its definitions and initiatives by id | a pack of Azure's rules, each resource's verdicts (`azure_policy`) on the subject of its `kind` (`azure_resource`), and Azure's exemptions as waivers. Below |
| `azure_advisor` | Azure Advisor's recommendations and postponements, from Resource Graph over `subscriptions` or `management_groups`, as the pod's workload identity | a pack of Advisor's recommendation types, each resource's verdicts (`azure_advisor`) on the subject of its `kind`, and postponements and dismissals as waivers. Below |
| `azure_defender` | Defender for Cloud's assessments, and Azure Policy's exempt states and exemptions behind an exempt one, from Resource Graph, as the pod's workload identity | a pack of Defender's assessments, each resource's verdicts (`azure_defender`), and the exemptions as waivers. Below |
| `azure_aprl` | The Azure Proactive Resiliency Library v2 at one commit, carried in the binary, and its queries run in Resource Graph as the pod's workload identity | a pack of the library's recommendations over the types the estate has, and each resource's verdicts (`azure_aprl`). Below |
| `command` | A program the estate runs, printing `{"kind", "key", "title", "fact", "value"}` per line | whatever it prints |
| `waivers` | A waiver file kept in git | waivers, beside any the catalog holds |

The `build` fact is what a repository's build files say, shaped by
`internal/buildfiles` for `github` and for `check` alike: `make` (the root
Makefile's `present`, `default` goal, explicit `targets`, and `deps`, each
target's prerequisites and the targets its recipe runs with `$(MAKE)`),
`workflows` (each file under `.github/workflows` with every job's
`runs_on`, a matrix's values included, its steps' `runs`, and the actions
it `uses`), and `apps` (each app a project file builds, by `platform`:
`ios` and `mac` from an Xcode project's `SDKROOT`, `android` from a Gradle
file that applies `com.android.application`, `mac` from a `package.json`
that depends on Electron or a `tauri.conf.json`, `windows` from a
`.csproj` that targets Windows).

Every source takes `name` (its name on the board and the stamp on its
facts; its type unless set, and two sources may not share one) and
`max_age` (how long the board carries its facts when it cannot read them;
24h unless set). A source that fails outright has every fact carried; one
that fails for a single subject records a miss, with why, and that fact
alone is carried. One that cannot read a whole place, such as a list its
catalog does not have, records a gap: the fact is a miss on every subject
of the kind, with why, its last readings are carried, and the board names
the gap beside the source. A gap is never a failed run, so everything else
the source read is judged as usual. A fact older than its max age is
dropped and the rules that need it say no data, naming the source and the
age.

With `posture: true`, the `orrery` source also reads the hub's access
posture, which its token needs the `posture.read` permission for: one
`access_hub` subject for the hub (`posture`), one `access_blueprint` for each
blueprint (`access`: when it came and was last reviewed, the fields since,
the fields open to whoever sees it, and the fields nobody but an admin
sees), and one `access_audience` for each audience (`audience`). The hub
keeps the rules and shows the facts; the `access` pack judges them. When the
posture cannot be read, those subjects are not there and the rest of the
pass still counts.

The `graft` source reads one program:

```yaml
- type: graft
  program_file: graft/program.yaml    # beside the settings file, or an https address
  program_file_token: ${PROGRAM_FILE_TOKEN}   # a bearer token, for an address that asks one
  hub: https://orrery.example.org
  token: ${ORRERY_TOKEN}
```

A program file that cannot be read fails the run, and the board carries
the last reading. A hub that cannot be read, or an action the hub lists
but the token may not read, is a miss on that lane's `lane_action` or that
runner's `runner_source` alone, so the file's rules still count. A lane
action the hub's posture does not list is missing, not unknown.

`azure_graph` does the same for a cloud estate's resources or security
recommendations, one Resource Graph query each. It reads the subscriptions
named, or the `management_groups` named, or everything the identity may
read. A query's `key` column (`id` unless named) is unique per row: the
rows are read in its order, a thousand at a time, and a read in which a key
comes back twice fails, because Resource Graph pages an unordered result by
position and so repeats some rows and leaves others out. Azure Policy's
verdicts come through `azure_policy`, never a query here.

### Azure Policy

Where a native policy engine judges a property, trellis does not judge it
again. Azure's rules live in Azure Policy, assigned at management groups,
and every exception is an exemption made in Azure with its reason. The
`azure_policy` source reads them and passes them through, so the board and
the catalog show Azure's rules, verdicts, and exemptions in one list beside
the estate's own. An estate deletes its own rule for a property once
Azure Policy judges it: one engine per property.

```yaml
- type: azure_policy
  max_age: 48h                     # Azure re-evaluates about once a day
  management_groups: [<root management group id>]
  kind: azure_resource             # the kind the catalog's Azure resources are mapped as
  tiers: [baseline, hardened]
  tuning:
    default: { severity: medium, tier: baseline }
    categories:                    # by a definition's policy category
      Security Center: { severity: high }
    definitions:                   # by definition name, a GUID for a built-in one
      <definition name>: { severity: critical, tier: hardened }
  exemptions:                      # the exemption metadata keys the estate writes
    owner: owner
    control: control
  frameworks:                      # by initiative name: whose controls its groups are
    <initiative name>: <framework>
```

Each pass it reads, over the management groups named:

- **Compliance states**, assignments, and exemptions from Resource Graph's
  `policyresources` table, page by page, waiting out its throttling. A
  query scoped to management groups sees what is assigned and exempted at
  a group; one scoped to subscriptions sees only theirs. Resource Graph
  holds no definitions.
- **Definitions and initiatives** from the management API by id, each
  read again after a day.

What it makes of them:

- **Rules.** One per policy definition, with each assigned initiative
  flattened into its members: `azure.<definition name>`, lower case. The id
  follows the definition, not an assignment, so moving an assignment keeps
  it; a definition assigned twice is one rule, and the worst state wins. A
  member Azure has not judged yet is still a rule. The title is the
  definition's display name, the fix its description. An initiative's
  compliance groups are the rule's `controls`, as `<framework>:<group>`,
  where the framework is the one `frameworks` names, or the initiative's
  name. Severity and tier are the estate's: `tuning.default`, laid over by
  the definition's policy category, laid over by its name. The rules run
  on the board only; a pipeline's check never reads Azure.
- **Verdicts.** Each resource's subject, keyed by its lower-case resource
  id, gets the `azure_policy` fact: per rule, Azure's `state`, the
  `assignments` that decided it, and the `exemptions` that cover it. A rule
  passes on `Compliant`, and on `Exempt` when the resource meets the
  policy anyway; fails on `NonCompliant`, and on `Exempt`, where the
  waiver below may cover it; and has no data on anything else Azure says,
  such as `Error`. A subject of the kind that any source brings, in any
  order, and no policy judges is outside every rule; when Azure Policy
  could not be read, every rule has no data on it.
- **Waivers.** A state never names its exemption, so the source finds it:
  made on the state's assignment, at a scope above the resource (a
  management group the resource is under, or a path that holds it), for
  the state's initiative member or every member, and with any resource
  selector holding. The exemption's description, or its display name, is
  the reason. Azure's `Waiver` is `accepted`, ending at `expiresOn`;
  `Mitigated` is `mitigated`, reviewed at `expiresOn`, with the control
  under the `control` metadata key. The owner is under the `owner` key.
  Each waiver keeps the exemption's id. A failure Azure exempts under
  several assignments needs an exemption for each, and they make one
  waiver that counts only if each would. A failure some other assignment
  finds non-compliant gets no waiver at all.

Azure allows an exemption with no end and no owner; trellis does not count
it. The board shows it with why, and the finding stays open until the
exemption gains both. The reader needs Reader at each management group
named.

An engine another source passes through may also hold Azure Policy
assignments: Defender for Cloud judges through its own initiative,
assigned on each subscription. `skip_assignments` names the assignments,
by name, whose verdicts `azure_policy` leaves out, so one engine judges
each property:

```yaml
  skip_assignments: [SecurityCenterBuiltIn]   # Defender's, which azure_defender reads
```

### Azure's other free assessors

Azure judges resources in three more places that cost nothing to read,
and trellis passes each through the way it passes Azure Policy: one
source each, a pack of the engine's rules brought each pass, a fact per
resource with the engine's verdicts, and the engine's own exceptions as
waivers. A rule's check reads the engine's verdict and nothing else; the
engine is the judge. Every one reads Resource Graph only, as the pod's
workload identity, so Reader at the management group (or on the
subscriptions) named is all it needs. Each verdict lands on the subject
keyed by the resource's lower-case id, the same key `azure_graph` and a
catalog mapping use, so a finding links to the resource's entity like any
other; a recommendation on a whole subscription lands on
`/subscriptions/<id>`. A resource any source brings, in any order, that
the engine does not judge is outside its rules; when the engine could not
be read, its rules have no data on it.

The three share their settings with each other:

| Setting | What it does |
|---|---|
| `management_groups`, `subscriptions` | What Resource Graph reads; everything the identity may read when neither is named |
| `kind`, `fact` | The kind a resource is (`azure_resource`) and the fact its verdicts are written as (the source's type) |
| `pack`, `title`, `family` | The brought pack's id, title, and family |
| `standard`, `pillar`, `pillars` | The standard rule every rule enforces, the pillar a rule serves, and a pillar by the engine's category |
| `tiers`, `tuning` | The pack's tiers, and each rule's severity and tier: it starts at the engine's own grade (High, Medium, Low) as its severity, or `tuning.default`'s when the engine gives none, with the default's tier; then `levels` (by the engine's grade), `categories` (by its category), and `rules` (by the engine's own id for the rule) lay over it |

A rule passes when the engine passes the resource, fails when the engine
flags it, and has no data when the engine says it could not judge. An
engine that holds nothing brings no pack.

**Azure Advisor** (`azure_advisor`) reads `advisorresources`:

```yaml
- type: azure_advisor
  max_age: 48h                     # Advisor checks again about once a day
  management_groups: [<root management group id>]
  tiers: [baseline, hardened]
  tuning:
    default: { tier: baseline }
    categories:
      Cost: { severity: low }
    rules:                         # by recommendation type id
      <recommendation type id>: { severity: high, tier: hardened }
  categories: [Cost, HighAvailability, OperationalExcellence, Performance]   # the default
```

- **Rules.** One per recommendation type: `advisor.<type id>`. The title
  is Advisor's problem, the fix its solution. The category picks the
  pillar (`Cost` is `platform/cost`, `Security` `platform/security`, the
  others `platform/operations`) and is carried as the rule's control, the
  category's Well-Architected pillar (`waf:Reliability` for
  `HighAvailability`). The impact is the severity.
- **Verdicts.** Advisor's `recommendationStatus`: `New` and `InProgress`
  fail; `Completed` passes when Advisor verified it (`SystemVerified`) and
  has no data when only a person marked it done; `Postponed` and
  `Dismissed` fail, with a waiver. Several recommendations of one type on
  one resource give the worst, and one Advisor still raises outweighs a
  postponed one.
- **Deleted resources.** Advisor keeps a recommendation for a while after
  its resource is deleted. One whose resource is in neither `resources`
  nor `resourcecontainers` judges nothing, and the source logs how many
  it left out.
- **Waivers.** A postponement ends when Advisor's suppression does; a
  dismissal never ends. Advisor records no owner and no reason a person
  gives, so an Advisor waiver never counts on its own: the board shows it
  with why, and the estate grants the exception in its own store (with a
  standard, the hub's exceptions).
- **Security** is left out by default: Advisor's security recommendations
  are Defender for Cloud's, and Advisor does not keep their state. Read
  them through `azure_defender`.

**Defender for Cloud** (`azure_defender`) reads `securityresources`:

```yaml
- type: azure_defender
  max_age: 48h
  management_groups: [<root management group id>]
  tiers: [baseline, hardened]
  tuning:
    default: { tier: baseline }
    levels:
      Low: { tier: hardened }
  exemptions:                      # the exemption metadata keys the estate writes
    owner: owner
    control: control
```

- **Rules.** One per assessment: `defender.<assessment key>`, titled by
  its display name, with Defender's remediation as the fix. Its severity
  is Defender's `metadata.severity`; its pillar `platform/security`; its
  control `waf:Security`; its category, for tuning, Defender's first.
- **Verdicts.** `Healthy` passes, `Unhealthy` fails, and `NotApplicable`
  leaves the resource outside the rule, unless its cause is `Exempt`: then
  it fails, with a waiver. Any other status has no data. An assessment of
  an Azure resource that is in neither `resources` nor
  `resourcecontainers` was deleted and judges nothing; a resource outside
  Azure is never listed there and still counts.
- **Waivers.** Defender exempts through Azure Policy, so the source finds
  the exemption as `azure_policy` does: the exempt policy state of the
  assessment's policy on the resource names the assignment and member, and
  the exemption made on it above the resource covers it. It is weighed
  the same way: `Waiver` is accepted until `expiresOn`, `Mitigated` is
  mitigated until then, and the owner and control are under the
  `exemptions` metadata keys. An exempt assessment with no exemption
  trellis can find stays open and says so. Defender's governance
  assignments are owners and due dates for a fix, not exceptions, and make
  no waiver.
- **What Resource Graph sees.** Every assessment of every subscription
  Defender for Cloud covers, the free foundational posture included, and
  of the AWS and GCP accounts its connectors read, keyed by the resource
  id Defender gives them. It does not hold a sub-assessment (one finding
  inside an assessment, such as a single vulnerability), Defender's
  regulatory compliance controls, or its alerts; those are not
  recommendations. A subscription where Defender is not registered has no
  assessments.

With `azure_policy` also running, name Defender's assignment in its
`skip_assignments`, so Defender's initiative is judged here only.

**The Azure Proactive Resiliency Library** (`azure_aprl`) runs the
library's own Resource Graph queries:

```yaml
- type: azure_aprl
  max_age: 48h
  management_groups: [<root management group id>]
  tiers: [baseline, hardened]
  tuning:
    default: { tier: baseline }
    levels:
      Low: { tier: hardened }
```

- **The library.** trellis carries the library at one commit in
  [`library.json`](internal/sources/aprl/library.json): each active
  recommendation on an Azure resource type with a query Resource Graph can
  run. The library publishes no tags, so a commit is its version, and an
  upgrade is `make aprl APRL_COMMIT=<commit>` and a release. `make aprl`
  fetches exactly that commit, and git checks every object by its hash.
  The board never reads the library's moving branch. A recommendation
  Advisor judges (one that names a `recommendationTypeId`) is left to
  `azure_advisor`.
- **Rules.** One per recommendation over a type the estate has, listed
  from Resource Graph's `resources` and `resourcecontainers`:
  `aprl.<guid>`, titled by its description, with its long description and
  link as the fix. Its impact is the severity; its pillar
  `platform/operations` (`platform/security` for a `Security` one); its
  controls `waf:Reliability` and `aprl:<category>`.
- **Verdicts.** A resource the query returns fails, with what the query
  says of it; every other resource of its type passes. A query Resource
  Graph refuses leaves its rule without data on every resource of its
  type, and is logged; when every query fails, the read fails and the
  board carries the last. The library has no exceptions of its own, so
  its waivers are the estate's.

### Reading a catalog

trellis names no Orrery blueprint or field. A catalog's blueprints and
fields are its estate's own words, so the `orrery` source reads only what
its `mappings` name. A mapping makes the entities of one blueprint into
subjects of a kind the packs judge, with a fact computed by
[CEL](https://cel.dev) expressions:

```yaml
- type: orrery
  url: https://orrery.example.org
  token: ${ORRERY_TOKEN}
  include: [standard]              # the mappings for a catalog on the blueprint standard
  mappings:
    - kind: storage_account        # the kind a pack judges
      blueprint: azure_storage     # the estate's list
      where: entity.fields.type == "storage_account"
      key: entity.fields.resource_id.lowerAscii()   # so azure_graph's facts land on the same subject
      fact: azure
      join:
        programs: { blueprint: program }
      fields:
        tls: entity.fields.minimal_tls
        shared_key: entity.fields.shared_key_access
        criticality: joins.programs[entity.relations.program[0].key].fields.criticality
```

| Setting | What it does |
|---|---|
| `kind`, `blueprint` | Required: the subjects' kind, and the list they come from |
| `where` | Keeps the entities for which it is true |
| `each` | One subject per element of a list, read as `item` |
| `key`, `title` | Key and title each subject; the entity's when unset |
| `fact` | The fact's name; the kind when unset |
| `fields` | The fact's fields, one expression each. Unset writes every field of the entity and its `relations` |
| `join` | Other lists an expression looks an entity up in, under `joins.<name>`, keyed by `key` (an expression over that list's `entity`; its key when unset), a list per key with `many: true` |
| `optional` | A list the hub has that cannot be read is a gap instead of failing the read |
| `links` | Ties each subject to others, a CEL list of `{kind, key}`, such as the workload an image runs in |
| `link` | A finding on the subject links to the entity; on unless `false` |
| `ref` | A finding on the subject links to another entity instead: `{blueprint, key}`, the key an expression, such as the scan of an image a workload runs |

An expression sees `entity` (`key`, `title`, `blueprint`, `fields`, and
`relations`, each a list of `{blueprint, key, title}`), `item`, and
`joins`, with CEL's optional fields (`entity.fields.?x.orValue(null)`), its
string, list, and set extensions, and three functions: `image(ref)` takes an
image reference apart into `ref`, `registry`, `tag`, and `pinned`;
`repo_url(url)` gives a forge URL's `base` and `folder`; `sum(list)` adds a
list's numbers, null when there are none. A field whose expression fails,
or reads what the entity lacks, is unknown, so a rule that needs it says no
data; one whose key cannot be computed is skipped and logged. A field the
catalog holds no value for is absent, so `entity.fields.?runbook.orValue("")`
is empty for a runbook nobody set, and a rule fails it. Two mappings
may write the same subject and fact; their fields add up.

Each pass the source first asks the hub which lists it has. A list a
mapping names that the hub does not have, or that the token may not read,
is a gap, never a failed read: the mapping writes nothing, its fact is a
miss on every subject of its kind, with the reason, what it read last is
carried while young enough, and every other list is read, judged, and
written as usual. So a list that arrives after the mapping that names it,
or a mistyped name, costs only its own subjects, and the board names it
beside the source. A list the hub has that cannot be read fails the whole
read, so a partial read never judges less than is there; with `optional`
it is a gap too. A mapping that joins a list that was not read is a gap
the same way.

The source asks the hub for only the fields and relations the mappings
read of each list, and of each list they join. An expression reads one by
name: `x.fields.name`, `x.fields.?name`, or `x.fields["name"]`, on the
entity or on any entity it reaches. A mapping with no `fields`, or an
expression that takes `entity`, its `fields`, or its `relations` whole,
asks for every one. The source keeps each page it read with the hub's
tag and sends the tag back on the next pass; a page nothing has moved on
is answered `304` and read from the copy kept. The copies live in the
process, so a restart reads every page once in full.

Quote an expression that holds `: `, ` ? `, `{`, or `[` at its start, or
write it as a `>-` block, so YAML reads it as one string.

`queries` lists saved queries of the hub by id, which a rubric's `query`
measure reads. A query that cannot be run is a miss on its subject, so the
criterion that reads it is unknown.

A mapping of kind `waiver` makes waivers: its fields are `rule`, `subject`,
`reason`, `owner`, `category`, `control`, `match`, `granted_at`,
`expires_at`, and `review_at`.

`include` adds the mappings of files, each a `mappings:` list: `safe_paths` is
the built-in [`safe_paths.yaml`](internal/sources/orrery/safe_paths.yaml), the
hub's own safe paths (`orrery_safe_path`) as `safe_path` subjects for the
judge; `standard` is
the built-in [`standard.yaml`](internal/sources/orrery/standard.yaml) for a
catalog on the blueprint standard, which gives the built-in packs their
facts (`repo` with `last_push`, `runs` with the folders and the `owners`
of what runs from a repository, `workload`, `image` linked to its
workloads, `scan` linked to the image's entity, `host`, `api`, `app` from
`sw_workload`, `program`, with its `guide` (how many
features it builds and how many pages explain them), `feature` from
`sw_feature` with whether its program keeps a guide and whether a page of it
explains the feature, `grant` on an `access_grant` from each
`entra_app_role_assignment` with its `role`, `principal_type`, `app`,
`account`, `holder` (`active`, `disabled`, or `gone`, through the
`entra_user` and `entra_group` lists), and the user's `user_type`, and
`application` from `it_application` with its `grants`, counted through
its `sign_in` Entra apps, and the `reviewed_at` of its latest
`it_access_review`, empty when none) and reads `plat_waiver`; any other is
a path relative to the config file.

The `command` source is how an estate brings a scanner trellis has no
source for: the program reads its tool, and a pack of the estate's reads
the fact. A source that fails leaves the rules that needed it at no data;
the rest still count.

## Waivers

A waiver names a `rule`, a `subject` (both as the board shows them), a
`reason`, an owner, and a `category`, and it ends. An `accepted` risk ends
on `expires_at`: debt the owner takes on. A `mitigated` one names the
`control` that meets the rule's intent another way and ends at
`review_at`. With no category, a waiver that names a control is mitigated
and any other is accepted. One that lacks what its category needs, names a
rule no pack switched on has, or runs longer than the estate's
`waivers.max_days` for its rule's severity (counted from `granted_at`, or
from now when it says none) does not count, and the board lists it with
why. Within `waivers.warn_days` of its end it is ending: the board shows
it and a sink gets an event. The Orrery adapter reads waivers through a
`waiver` mapping, from whatever list the estate keeps them in, and the
`azure_policy` source makes Azure's exemptions waivers. The board
counts the waivers on each rule: a pile on one rule says the rule is
wrong. Git, where waivers are kept, is their history.

A waiver file holds the same waivers for an estate whose catalog keeps
none (the `waivers` source), and for `trellis check`, which reads
`trellis.waivers.yaml` in the app's folder, or the file `-waivers` names.
That is how a pipeline accepts a change the gate flags on purpose, such as
a definition that now documents a body its route always required:

```yaml
waivers:
  - rule: api.breaking
    subject: github/example/app/v1
    reason: The definition now documents the body the route always required.
    owner: the API's owner
    category: accepted
    granted_at: 2026-11-04T00:00:00Z
    expires_at: 2026-12-01T00:00:00Z
    match: POST /v1/things now requires a body
```

`match` narrows a waiver to the findings whose detail holds that text. A
waiver without it covers every finding of its rule on its subject, so a
gate waiver should name the change it accepts: then a different break on
the same API still fails the gate.

## The standard

An estate keeps its standard in a Vantage hub: its lines (one position
each, on a record), the packs that check them, and the exceptions to them.
trellis judges by it. With `standard` in the settings, each pass reads the
newest published edition of one scope, the estate's top scope, and its
exceptions in force, over the hub's REST API with a token of its own
(TRL-5003):

```yaml
standard:
  url: https://vantage.example.org
  token: ${VANTAGE_TOKEN}        # a viewer's token; never text in the file
  scope: organization:acme       # estate, the default, for a hub with no tree
```

- **Packs install by version and hash.** An edition pins each pack it
  carries: its id, version, `sha256:` over the pack file's bytes, its
  origin (`starter`, one of trellis's sets, or `estate`, the estate's own
  in `packs.dir`), its parameters, and whether it is on. trellis installs
  the body that matches: a built-in pack, or one in `packs.dir`. With a
  standard, `packs.on` is left out; the edition says which packs are on.
  Its parameters are laid over `tuning.yaml`'s, and a parameter the pack
  does not offer refuses the edition.
- **A pack a source brings is named, not pinned.** A source such as
  `azure_policy` brings its pack each pass, made from the engine's rules,
  so no hash can pin it. An edition names it with origin `source`, the
  pack's id, the name of the source in this file that brings it
  (`source`), and whether it is on; it has no version, hash, or
  parameters. A line's `checked_by` may name the pack or its rules
  (`azure-policy.azure.<definition>`): the line is named on the rules each
  pass the source brings them, so an exception to it sets aside the
  engine's exemption behind it. The same pack brought by another source is
  refused, and one pinned `on: false` is not judged. A brought pack the
  edition does not name is judged as before.
- **An install runs each pack's cases first.** Every rule's failing,
  passing, and no-data fixture: a built-in pack's at its defaults, as
  trellis's own tests hold them, and the estate's own packs' from
  `packs.dir/testdata` under the estate's tuning, as `trellis test` holds
  them. A pin no pack matches, a line whose `checked_by` names nothing or
  a pack the edition does not pin, or a case that fails refuses the
  edition. The edition it had stays in
  force, and the board's JSON says which was refused and why
  (`standard.refused`). An edition is read again each pass and installed
  when its hash changes.
- **The last edition that installed survives a restart.** With `history`
  in the settings, each install keeps a bundle in its database: the
  edition and every file the install read (the packs, their cases, the
  tuning, and the sets). A start whose live edition cannot be read or
  will not install makes the kept one again through the same install,
  serves it, and says so: `standard.degraded` in the board's JSON, a
  warning on the page, and `trellis.standard.install` with outcome
  `kept`. Each pass then tries the live edition again. With no history,
  or nothing kept, such a start stops trellis: it would not know what to
  judge. So an estate may pin a pack's new hash before the file lands:
  the board keeps judging by the edition in force until it does.
- **Each verdict names its line.** A line's `checked_by` names a pack
  (every rule), `pack.tier` (every rule of that tier), or `pack.rule`.
  Each finding and each rule's numbers carry the lines that check the
  rule (`lines`: the citation, the text, the binding word, and the
  edition), on the board, in its JSON, and in the catalog's `line` field.
- **A new estate starts with the baseline set.** trellis ships built-in
  sets of lines, each with the packs that check it, versioned with
  trellis (`sets/`, and `trellis sets` prints them as an estate adopts
  them). Every pack of the `baseline` set that the top scope's edition
  does not pin is judged at its built-in version, so a scope with no
  edition yet is judged from its first day. Its verdicts name the set's
  own line, such as `baseline/interfaces.defined`, until a line of the
  estate's checks that rule. The estate adopts a set in its standard: it
  pins the set's packs (origin `starter`), sets their parameters, pins one
  `on: false` to turn it off, or every one to disable the set, and writes
  a record for each line it takes in. Every other set, such as `desks`,
  is offered and never applied.

### Exceptions

With a standard, the hub is the estate's one authoritative store of
exceptions. An exception bends one line on the things it names; trellis
sets it aside on every rule that checks the line, or, when it names
`rules`, only on those. A rule is named as the line's `checked_by` names
it (a pack, `pack.tier`, or `pack.rule`). A named rule that no longer
checks the line, because the line dropped it or its pack is off, waives
nothing: the board lists it as not counting, with why, and the line's
other rules stay judged. A thing is a subject's
key as the board shows it, or the key, `#`, and text the finding's detail
holds, to bend the line on one finding only, as a waiver's `match` does:

```markdown
---
line: ACME-3001
rules: [interfaces.api.breaking]
covers:
  scope: organization:acme
  things: ["github/acme/app/v1#GET /v1/builds is gone"]
safeguard: The route's one caller ships in the same release.
ends: 2026-12-14
---

The route listed jobs the build system no longer has.
```

An exception that names no thing does not count, and the board says so.
It ends as its last day ends, its safeguard is the control that stands in
until then, and it is still held to `waivers.max_days`.

A waiver from any other store (a waiver file, the catalog's list, a policy
engine's exemptions) counts only while an exception for the same rule and
subject, ending the same day, stands behind it. The end may fall during
the exception's last day or at the next midnight, so an engine's
exemption written from the exception with the same end agrees. Every
other waiver is listed with why it does not count. Without a standard, no
store is above another.

## Configuration

One file, read from `-config` or `TRELLIS_CONFIG`. `${NAME}` is read from
the environment, so secrets never sit in it.

```yaml
estate: acme
public_url: https://trellis.example.org
refresh: 15m
sign_in:
  mode: headers              # headers: trust a sign-in proxy's headers; open: a laptop
  email_header: X-Forwarded-Email
  groups_header: X-Forwarded-Groups
  roles: [Viewer]            # empty admits anyone the proxy signed in
packs:
  dir: /etc/trellis/packs    # the estate's own packs and its tuning.yaml
  on: [security, telemetry, build, interfaces, catalog]   # only with no standard
  rubrics: [platform]        # only with no standard: the rubrics scored; all when left out, [] for none
  rollup: { security: { mode: worst } }   # a pack's own rollup
# standard: { url, token, scope }   # The standard, above: then the edition says which packs are on
rollup: { mode: share, green: 95, amber: 80 }  # or worst, the default
deadlines: { critical: 7d, high: 30d, medium: 90d, low: 180d }
owners:                      # CEL per kind over the facts and linked; "*" for the rest
  repository: 'runs.owners[0]'
  image: 'linked.workload[0].workload.namespace'
  app: app.owner
waivers:
  max_days: { critical: 30, high: 90, medium: 180, low: 365 }
  warn_days: 14              # 14 unless set
sources:
  - { type: orrery, url: "https://orrery.example.org", token: "${ORRERY_TOKEN}", include: [standard] }
  - { type: kubernetes, cluster: cluster-a }
  - { type: signing, subjects: '^ghcr\.io/example/', identity: '^https://github.com/example/', issuer: https://token.actions.githubusercontent.com }
  - { type: github, owners: [example], token: "${GITHUB_TOKEN}", max_age: 6h }
  - { type: definitions, github_token: "${GITHUB_TOKEN}" }
  - type: telemetry
    declarations: /etc/trellis/declarations
    prometheus: http://prometheus:9090
    loki: http://loki:3100
    tempo: http://tempo:3200
    catalog: sw_workload
    labels: { edge_access: '{app="edge", site="{host}"}', edge_path: path }
sinks:
  orrery:
    url: "https://orrery.example.org"
    token: "${ORRERY_PUSH_TOKEN}"
    write: { finding_security: sec_finding, finding_platform: plat_finding, verdict: plat_verdict, pack: plat_pack, pillar: plat_pillar }
    scorecards: { field: "trellis_{pack}_checks" }   # optional: a scorecard per tiered pack
    # rubric roles and rubric_scorecards: Rubrics, below
browser_telemetry: { url: "${FARO_URL}", key: "${FARO_API_KEY}" }
machine:                     # who may call the machine door, by token
  callers: [{ name: orrery, token: "${TRELLIS_ORRERY_TOKEN}" }]
gate:                        # the judge of one change: The judge, below
  packs: [acme-gate]
  default_approvers: [{ field: team, values: [platform] }]
  annals: { url: "http://annals-api.annals:8081", token: "${ANNALS_TOKEN}" }
  safe_paths: safe_path
```

The estate's tuning sits beside its packs, so the board and every
pipeline read the same file:

```yaml
# /etc/trellis/packs/tuning.yaml
params:
  security: { allowed_registries: [ghcr.io, docker.io], active_days: 90 }
scopes:
  security:
    # Branch protection and CI only where something runs.
    maintained_repo: '!repo.archived && !repo.fork && size(runs.folders) > 0'
```

The rollup is a position the estate takes. Worst suits a small estate
where every subject matters; share suits a large one, where one stale
corner should not hold every group red, while a critical finding still
does. Subjects keep their own worst-of level either way.

The session port trusts the sign-in proxy's headers, so the network must
let only that proxy reach it. The machine door, `listen.machine`, is
`:8081` unless set (`listen.health`, its old name, sets the same address).
It takes bearer tokens only and never reads an identity header, so a
forged header from inside the cluster proves nothing. It answers the
probes, `/healthz` and `/readyz`, with no token, and `POST /v1/judge`,
[the judge](#the-judge), to the callers `machine.callers` names:

```yaml
machine:
  callers:
    - { name: orrery, token: "${TRELLIS_ORRERY_TOKEN}" }          # from the environment
    - { name: deploy-bot, token_file: /var/run/secrets/trellis/deploy-bot }   # a file the estate mounts
```

A token is `${NAME}` or a `token_file`, never text in the settings, at
least 32 characters, and each caller's own; trellis refuses to start
otherwise, and with a `gate` and no caller. A call with no token, another
scheme, or a token no caller has is `401`, and the log says the route and
why, never the token; an admitted call logs the route and the caller. A
token file is read at start, so a new token takes a restart. Let the
estate's network policy admit only the callers to the port.

Every route on both ports is shut to whoever does not say who they are,
before the route runs, but the short lists of public doors in `Session` and
`Machine`, each with its reason. A change another site sends is refused, and
only the board's own pages may frame it. Whoever keeps trying tokens nobody
was given, or doors nobody opens, is logged and counted in
`trellis.abuse.suspected`; `trellis.auth` counts who was let in and who was
not. Set `CLIENT_ADDRESS_HEADER` to the header a proxy in front writes a
caller's address to, where one does. `deploy/kubernetes/networkpolicy.yaml`
keeps the board to the pods the estate labels as its sign-in proxy.

The control port, `listen.control`, is `127.0.0.1:8082` unless set, and
trellis refuses any address that is not loopback. It answers one route,
`POST /v1/refresh`, which runs a pass and answers when the pass and its
sends are done. Whoever may exec into the pod, or forward a port to it,
may ask; nobody else can reach it. After a change the board should see
now, such as a field added to a catalog blueprint, ask for a pass instead
of restarting the board or waiting for the next one:

```bash
kubectl -n trellis exec deploy/trellis -- /app/trellis refresh
```

It prints each source's outcome and each sink's, `orrery` and `webhook`,
with what the sink could not deliver: a write the hub failed, entities it
rejected, or a scorecard it refused. It exits 1 when a source or a sink
failed. A pass asked for while one runs is the pass right after it, shared
by every ask until it starts; the schedule's own pass skips while one
runs. `GET /v1/board` carries no sends; the pass answer and the logs do.

In a container, the board keeps Go's heap to 85% of the container's
memory limit (cgroup v2 `memory.max`), so the collector works harder
before the kernel would kill it. A `GOMEMLIMIT` set in the environment
wins. Give the container room for the estate's live set: a few hundred MB
for some thousands of subjects judged against a few hundred policy rules.

`listen.profile` names a third address, off unless set, that serves Go's
profiles of the process under `/debug/pprof/`, for the day the board needs
more memory or time than its estate explains. A profile holds whatever the
process holds, so trellis refuses any address that is not loopback; reach
it by port-forward:

```yaml
listen: { profile: "127.0.0.1:6060" }
```

```bash
kubectl port-forward deploy/trellis 6060 &
go tool pprof -top http://127.0.0.1:6060/debug/pprof/heap
```

## In a repository's pipeline

```yaml
- uses: actions/checkout@v7
  with: { fetch-depth: 0 }      # the release tags, for comparing definitions
- uses: orchard-suite/trellis@v4.0.0       # pin the release's commit SHA in production
  with:
    packs: build,interfaces
    match: myapp-v*             # in a repository of several packages
    fail-on: high
```

Or run the binary: `trellis check -packs interfaces -match 'myapp-v*'`.
An estate that keeps a standard adds `-standard https://vantage.example.org
-scope organization:acme`, with a viewer's token in `$VANTAGE_TOKEN`: the
packs are then the scope's edition, `-packs` picks among them, and a
waiver in `trellis.waivers.yaml` counts only with an exception behind it.
`-packs-dir` names the estate's packs folder, so the check reads the same
packs and `tuning.yaml` the board does. An open finding at or over
`-fail-on` fails the job. An announced rule's finding prints as `soon`
with the day it counts from, and never fails it. A counted rule with no
data prints with why; `-unchecked fail` fails the job on one.

## The board

`/` has six views. Overview gives the verdict by the estate's rollup and
the share conformant, the counts of open, overdue, unchecked, waived,
announced, and draft findings, each pack, what changed since the last
pass, the owners with the most open and overdue, each pillar from live
state, and each source with what it missed and carried and each place it
could not read, with why. Findings lists
them by state, owner, and deadline, marking those judged on carried facts.
Subjects lists everything checked; a subject opens with every fact, the
source that read it, and when. Owners lists who answers for what. Rules
shows each rule's health: how it answered across the estate, and which
ones mostly lack data, read facts nothing writes, or draw waivers.
Waivers lists each exception by status, with what it covers.

- `GET /v1/board`: the estate's tally and rollup, each pack, kind, pillar,
  and owner, every rule with its answers, each source's run, the waivers
  with their status, and the last pass's events.
- `GET /v1/findings?pack=&kind=&severity=&rule=&pillar=&control=&owner=&state=&overdue=true`:
  findings in every state and every subject with its level.
- `GET /v1/subject?kind=&key=`: one subject with its findings, unchecked
  rules, and every fact with its source and when it was read: what a
  person or an agent needs to fix it, in one answer.
- `POST /v1/refresh`: run a pass now (same origin only). It answers at
  once; the page loads the pass when it is done.
- `GET /apple-touch-icon.png`, `/icon-192.png`, `/icon-512.png`, and
  `/manifest.webmanifest`: what a device reads to add the board to a Home
  Screen or install it as a desktop app. A device fetches them without a
  session, so they are the only routes on the session port that skip the
  sign-in check. Their source is `internal/web/app/app-icon.svg`, rendered
  with `rsvg-convert -w N -h N`.

Each pass's events say what changed since the one before: a finding
`opened`, `resolved`, `waived`, gone `overdue`, or `unknown` (it had no
data, so nobody can say it was fixed), and a waiver `waiver_ending` or
`waiver_ended`, each with its owner.

## The judge

The judge routes one change to a live thing before it runs. A runner, such
as a hub's action, hands it a change statement, the platform kit's shape
(the `change` package): who asks, what it touches, the digest of the exact
artifact, where it applies, its predicted effects, and the parts its writer
could not name. The judge answers a route: no one, so the change runs at
once, or the people who must look first, with why. It is the same judge as
the board's, with its own packs, and it is off the board: no gate rule is a
finding, a count, or a catalog write.

```
POST /v1/judge                    on the machine door, with a caller's token
Authorization: Bearer <token>
{"statement": <change.Statement>}
```

| Answer | When |
|---|---|
| `200` `{"judge": {"name": "trellis", "version", "pack"}, "route", "reasons", "drafts"}` | The judge answered. |
| `401` `{"error": "unauthorized", ...}` | No token, or one no caller in `machine.callers` has. |
| `400` `{"error", "reason"}` | The kit's validator refused the statement, against the base effect kinds and every gate pack's; `error` is the kit's reason, such as `unknown_kind` or `bad_applier`. Also `bad_json` and `missing_statement`. |
| `503` `{"error": "judge_off", ...}` | The settings have no `gate`. |
| `500` `{"error": "judge_failed", ...}` | The answer would break the kit's rules for a route. |

A runner sends the change to people on any answer but `200`. The `route`
is `to` (`no_one` or `people`), and for people `grants` (who may decide,
in the runner's own terms for approvers: the values of a field, on the
entity or along a path from it), `quorum` (at least 1), `by` (when they
decide by), and `start` (the earliest it may run). Each of `reasons`
names an `effect` (its index), a `part` (the index of an unknown part), a
`fence`, or a `rule`, with the `proof` the judge held for the effect, and
`says` it in plain words: a rule that asks says its `detail`, a fence says
why it holds, and a route of no one names each rule that judged the change
and let it pass, saying its `aim` (its `title` where it has none), so a
pass is written down with why. Words the kit would refuse as plain (a
value, an address, a token) are never said. The route and its reasons
always pass the kit's `ValidateRoute`. `pack` names
the estate's gate packs that count, as `id@version`, comma separated, or
the base pack when none does. `drafts` holds, for each gate pack that does
not count yet, whole (`status: draft`) or in part (a rule drafted, or
announced with `from`), what it would have answered: the base pack's
counted rules and its own, as if it counted alone.

`trellis judge` hands a statement to the running board as a caller, so it
gives the very answer the runner gets:

```bash
kubectl -n trellis port-forward svc/trellis-machine 8081 &
TRELLIS_TOKEN=... trellis judge statement.json
```

### Gate packs

A gate pack is a pack with `family: gate`, in `packs.dir` with the others
and tuned in the same `tuning.yaml`; `gate.packs` names the ones the judge
reads, and `packs.on` never names one. Its rules run in the gate stage
alone. A gate rule judges a `change` (once), an `effect` (each one), or an
`unknown` part (each one), needs no severity, has no tier, and names a
route:

```yaml
- id: effect.grants-access
  title: A change grants access
  kind: effect
  standard: human-access-only-through-project-role-groups-assigned-in-on
  pillar: platform/security
  skip: [{ if: effect.kind != "grants", because: the effect grants nothing }]
  needs: { effect.size: the writer did not say how many principals it grants }
  check: effect.size == 0
  detail: 'plural(effect.size, "principal", "principals") + " gain access"'
  fix: Grant access through a role group, or ask the platform team.
  route:
    grants: [{ field: team, values: [platform] }]   # empty: the default approvers
    quorum: 1                                       # 1 unless set
    by: now + duration("24h")                       # CEL that gives a timestamp
    start: now + duration("1h")                     # CEL that gives a timestamp
```

A rule that passes, or does not apply, asks no one. One that fails, or has
no data, asks the people its route names: no data is never a pass. Every
rule's answer joins the strict way: any rule that asks people wins over no
one, the grants join (one grant per path and field, each value once), the
largest quorum stands, and the earliest `by` and the latest `start`. A
gate pack's `kinds` adds the estate's own effect kinds in the kit's shape
(`name`, `family`, `means`, `unit`, `watch`), and may give a base kind its
own watch. `deploy/kubernetes/packs/example-gate.yaml` is an estate's gate
pack with its fixtures.

The built-in base pack, `gate`, always counts, and no estate pack replaces
it. Its rule `effect.disruption-unproven` asks people for a disruption the
watch has not proven past claimed. Beside the packs, the judge holds the
fences, which no pack turns off:

- `unknown`: an effect whose proof is unknown, and every part in the
  statement's `unknown`, asks people.
- `asker`: a route of no one for a change whose `applier` is `asker`, the
  machine that asked, asks people.
- `judge_down` is the runner's, for a judge that did not answer; the judge
  never gives it.

When a fence or a rule asks people and no rule named grants, the route
asks `gate.default_approvers`.

Every gate subject has `change`: the statement (`key`, `digest`,
`writer`, `actor`, `things`, `artifact`, `applier`, `effects`, and
`unknown`). An effect's adds `effect`: its `index`, `kind`, `family`,
`unit`, `subject`, `path`, `size`, `undo`, `claim`, `proof` (`level`,
`read`, `watched`, `clean`, `harm`, `blind`, `last_seen`, `error`),
`safe_paths` (each `path`, `proven`, `proven_at`, `failed_at`), `safe`
(its path is one the watch proved on the thing after it last did harm),
`held` (the catalog holds the thing), and `leaning` (how many subjects on
the board are linked to it, either way); `held`, `leaning`, and
`safe_paths` are null until the board has read the catalog. An unknown
part's adds `unknown`: `index`, `thing`, `part`, and `why`. `linked` holds
the board's subjects for the thing an effect or a part names, by kind, and
for a change every thing it touches.

### Proof

Before the rules run, each effect gets its proof. An exposure (`opens`,
`grants`, `loses`, `costs`, or an estate kind of that family) is proven
by the statement itself once the applier recomputes it, so it is
`claimed` and never read. A disruption is read from Annals by key, never
by a scan: `GET /v1/proof?kind=&blueprint=&path=`, each key once, 16 at
a time. From its counts:

| Level | When |
|---|---|
| `claimed` | No watch saw the key clean, or one saw it do harm, or the estate keeps no `gate.annals`. |
| `rehearsed` | At least one clean watch, and no harm, or harm the thing's own safe path by the same path absorbs: proven after it last did harm. |
| `measured` | `measured_after` clean watches (`params.gate.measured_after` in `tuning.yaml`, 5 unless set), on the same terms. |
| `unknown` | Annals did not answer, or not within the limit. The `unknown` fence asks people. |

The key read cannot tell which artifact a clean watch saw, so `rehearsed`
means the key was seen clean, not this artifact. The hub keeps each
thing's safe paths itself; the `orrery` source's `safe_paths` include maps
them as `safe_path` subjects, which `gate.safe_paths` names.

### Settings

| Setting | What it does |
|---|---|
| `gate` | Turns the judge on. Without it `POST /v1/judge` answers `503`. With it, `machine.callers` names at least one caller. |
| `gate.packs` | The estate's gate packs in `packs.dir`, in order, beside the base pack. A draft among them only answers in `drafts`. At most 8. |
| `gate.default_approvers` | Required. Who decides when a fence or a rule asks people and no rule named anyone: a list of grants, such as `[{ field: team, values: [platform] }]`. The judge does not start without them. |
| `gate.annals` | `url` (the API port) and `token` (a reader token Annals issued): where proof is read and replays read past changes. Without it no disruption is proven past claimed. |
| `gate.safe_paths` | The kind the catalog's safe paths are mapped as, `safe_path` with the `safe_paths` include. None when empty. |

### Speed

`BenchmarkJudge` (`go test ./internal/gate -run '^$' -bench BenchmarkJudge
-benchtime 200x`) judges at the suite's scale target: a million catalog
things in memory, statements with 1,000 effects and 1,000 things (the
kit's limits) over every base kind and an estate's own, the base pack and
the example gate pack, and every disruption's proof read from Annals over
HTTP. Measured on 2026-11-27 on an Apple M4 Max: 13 ms a judgment, the
slowest of 800 at 25 ms, of which the rules take 8 ms; the catalog's index
of a million things builds in 0.9 s, once a pass. The judge waits at most
1 s (`gate.Limit`) for proof reads: forty times the slowest judgment, for
a slower node and Annals over a real network. A read not back by then is
no proof, so the effect asks people, and the judge still answers.

### Replay

A draft gate pack is replayed before it counts:

```bash
trellis replay -config config.yaml -pack acme-gate-next -since 30d
```

It reads from Annals (`GET /v1/events`, with `gate.annals`' token) every
`change.stated` record in the range, and every `change.ended` and
`change.observed` record since its start, joined by the change each names.
It judges each change with the pack as a draft, at the time it was stated,
with proof as it stood then: Annals' counts now, less what the watch saw
from that time on. It prints the changes judged, how many it would have
`asked` of people and `passed` to no one, the `misses` (passed, and the
watch then saw harm), the `blind` (passed, ran, and no watch could see),
and the `needless` asks (asked, ran, and the watch saw them clean), and
exits 1 on a miss. `-packs-dir` tries a folder of gate packs beside the
configured ones, and `-catalog=false` skips the pass of the sources that
gives the rules the catalog. A change's record keeps its whole statement, unknown parts
and all, so the `unknown` fence fires in a replay as it did live; a
record stored before Annals kept the statement's own part replays without
them, and `partial` counts those.

## Findings in the catalog

The Orrery sink writes into the blueprints its `write` settings name, so an
estate keeps its own words:

```yaml
sinks:
  orrery:
    url: https://orrery.example.org
    token: ${ORRERY_PUSH_TOKEN}
    write:
      finding_security: sec_finding   # the security family's findings
      finding_platform: plat_finding  # every other family's
      verdict: plat_verdict           # one per subject and tiered pack
      pack: plat_pack                 # the packs the board judges with
      pillar: plat_pillar             # the list a finding's pillar is in; unset links none
      rule: plat_rule                 # every rule judged with; unset writes none
      waiver: plat_weighed_waiver     # every waiver weighed; unset writes none
```

A role left unset is written under its own id from
[`blueprints.yaml`](blueprints.yaml): `finding_security`,
`finding_platform`, `verdict`, `pack`; `pillar`, `rule`, and `waiver`
are written only when named. The sink offers those blueprints
on its first pass, and again on a pass that finds a new list to link to,
then writes each pass's open findings and verdicts as one snapshot
under scope `trellis`, so a finding that clears, or that a waiver now
covers, leaves the hub. Where the hub takes sightings, each batch names
its entities by a digest of what it sends first, and sends in full only
the ones the hub asks for, so a pass costs what changed. A finding judged on carried facts stays, marked
`carried`, instead of leaving and coming back. A finding is keyed
`rule/subject`, and carries its `owner`, `due` and `overdue` from the
estate's deadlines, `days_open`, and `as_of`, the day its oldest fact was
read. It links to the
entity its subject came from, through a relation named after that entity's
blueprint, which the sink adds for every list a mapping reads that the hub
has; it links its pillar when `pillar` is set. The hub refuses a relation
to a list it does not have, so a list a mapping names that the hub lacks
gets none until the pass that first finds it, with no restart. An offer
the hub refuses is made again next pass, and the pass is still written, to
the blueprints the hub last took; nothing is written only while the hub
has taken none.

A verdict is one subject judged by one tiered pack, keyed
`pack/kind/subject`: the tier it reached and its rank (1 for the lowest, 0
for none), and the pack's open findings and no-data rules on it. A rule
with no data holds the subject below its tier, so a scorecard that levels
on `tier_rank` never counts missing data as a pass. Its `checks` is an
object of every counted rule of the pack that has a tier and applies to
the subject, by rule id, each `pass` (passed, or failed under a valid
waiver), `fail` (an open finding), or `unknown` (no data), such as
`{"vm.backup": "pass", "vm.drill": "unknown"}`; a rule that does not apply,
a draft, and an announced rule are left out. The subject reaches a tier
exactly when every rule there of that tier or a lower one is `pass`. Draft packs write
none, and `verdicts: false` turns them off. Each pack the board judges with
is written under scope `trellis-packs`, with its version and tiers, its
`level` by the estate's rollup, its `conformant` share, and its `overdue`
count, so the catalog records which version of each standard the estate
adopted and how the estate stands against it. The catalog counts these
fields; it never judges the facts again.

With `rule` set, each rule the pass judged with on the board, written in a
pack or brought by a source, is written with the packs, keyed by its id:
its pack, kind, severity, tier, controls, `status` (`counted`,
`announced`, or `draft`), fix, `source`, and how it answered across the
estate (`pass`, `fail`, `nodata`, `na`, `waived`, `overdue`). With
`waiver` set, each waiver the pass weighed, from every store, is written
with the findings, keyed `store/rule/subject`: its `status` (`active`,
`ending`, `ended`, or `rejected`), the `problem` when it does not count,
its reason, `category`, owner, control, `ends`, the store it came from
(`source`), its `id` where it was granted, and the findings it `covers`.
It links to the entity its subject is when a finding names it. So a
person reads every rule, every verdict, and every exception with its
reason in one place.

With `scorecards` set, the sink also puts one hub scorecard per tiered
pack that is not a draft and judged an entity the catalog holds, whose
rules are the pack's own:

```yaml
sinks:
  orrery:
    scorecards:
      field: trellis_{pack}_checks       # the summary field on each blueprint that holds a pack's checks
      id: trellis_{pack}                 # the scorecard's id; trellis_{pack} when unset
      packs:                             # optional: only these packs, each with its own id or title
        recoverable: { id: recoverable }
        secure: { title: Secure (trellis) }
```

`{pack}` is the pack's id with every character outside `[a-z0-9_]` turned
to `_`. The scorecard's levels are the pack's tiers; on each blueprint the
pack's entities carry, its scope is the entities whose `field` is set, and
each counted tiered rule of the kinds whose subjects carry that blueprint
is a rule of its tier's level, titled by the rule's `aim` (else its title),
with its title as the description and its `fix`, and `judged` by the
entry under its rule id in `field`. Trellis names no blueprint or field:
the field, the ids, and the titles are this setting's, and the blueprints are the
entities' own. A scorecard is put only when it differs from the one last
put, so a steady estate sends nothing, and a failed put never fails the
pass. The hub refuses until an admin gives trellis's source the
`scorecards` grant; trellis says so once per pack. With `packs` set, only
the packs it names get one, so a pack whose kinds the estate gives no
checks field is left out instead of refused each pass. Unset puts none.

The source token needs every blueprint the sink writes into;
the read token needs every list the mappings read.
`deploy/orrery-catalog/model/trellis.yaml` adds, for an estate on the
blueprint standard that writes the names above, a count of open findings,
the tier trellis gave each kind of entity, and each pack's checks as a
summary field, `trellis_<pack>_checks`, which the sink's scorecards read
when `scorecards` sets `field: trellis_{pack}_checks`. It holds no
scorecard: the sink puts them. Every built-in pack has tiers, so every
judged entity has a verdict, and an entity trellis had no data on reaches
no level.

## History and trends

With `history` set, trellis keeps what it judged over time in a
PostgreSQL database it owns, and every pass sends the recent trend along
with the current state:

```yaml
history:
  url: postgres://trellis@db.example.org/trellis?sslmode=require
  sign_in: azure          # Entra token as the pod's workload identity; password uses the URL's
  retention_days: 730     # closed spans and daily totals older than this are dropped
```

It records changes, never copies, so it stays small: a finding is one span
from when it opened to when it closed, a subject's tier in a tiered pack is
one span per tier it held, and each counted pack has one row of totals per
day. A finding whose rule now has no data stays open: no data is not a
fix. Each pack's version is recorded as it changes, so a finding that
opens in the pass its pack changed is marked `cause: rule`, and the
others `cause: subject`. Only counted findings keep history. The tables
are made, and brought up to date, on start.

What each pass sends to the catalog, from the last 90 days:

- A finding: `first_seen` from history, which also sets its deadline, so a
  restart never resets one; `reopened`; and `cause`.
- A verdict: `trend`, a hub `trend` field of the tier ranks it changed to,
  drawn as steps and labelled with the pack's tiers, linking to the subject
  on the board; `tier_since`, `tier_best`, and `tier_direction`.
- A pack: `trend` (the share conformant, one point per day), `change_7d`,
  and `change_30d`.

The trend field holds only the points where a value changed, so a row is
rewritten only when its tier changes, not on every pass. The board's
subject drawer shows the full 90 days, and `GET /v1/history` answers
`?kind=&subject=`, `?rule=`, or `?pack=` with `&days=` up to 1095.

An estate without a catalog trellis writes to sends each pass on with the
`webhook` sink (`sinks.webhook: { url, token }`): the estate's level and
tally, each pack's, pillar's, and owner's, every open finding, and the
pass's events, each with its owner, as JSON. A chat or a ticketing system
routes each event to whoever answers for it.

## Rubrics

A rubric is one weighted score of the estate against its own written
standard. It reads the verdicts the judge already gave and judges
nothing again: categories of criteria, each worth points, each with one
measure, bands that make the measure met, partial, or missing, or credit
that grades it in proportion, the one action that meets it, and that
action's effort. A rubric may weigh each subject by how much it matters,
and may leave what nothing reads yet out of its score
([graded, weighted, and read](#graded-weighted-and-read)). trellis scores every
rubric the board holds on every pass, keeps one score a day, says what
moved since the day before and why, and ranks what to do next. An
[aggregate](#aggregates) scores the whole platform from other rubrics'
scores, each weighted.

### The file

A rubric is a YAML file in the packs folder's `rubrics/` folder
(`<packs.dir>/rubrics/<id>.yaml`), with its cases in
`rubrics/testdata/<id>.yaml`. This one is
[`deploy/kubernetes/packs/rubrics/platform.yaml`](deploy/kubernetes/packs/rubrics/platform.yaml):

```yaml
rubric: platform                 # the id: lower case, digits, dot, dash, underscore
title: Platform build
about: >
  How well Acme's platform is built against its own written standard.
version: 2                       # a whole number; the change log has one entry per version
better: higher                   # higher: met criteria earn points; lower: unmet ones count against
max: 100                         # the categories' weights add up to it
subject: { kind: organization, key: acme }   # what the score is about, as the judge keys it
owner: { kind: team, key: platform }         # optional: who answers for it
document: acme/platform-rubric   # optional: the Vantage document, workspace/document, that publishes it
report: https://catalog.example.test/reports/platform-score   # optional: a report that reads it
categories:
  - id: delivery
    title: Delivery
    about: Every repository is built and shipped the one way the estate builds software.
    weight: 40                   # its criteria's points add up to it
    criteria:
      - id: agents-md            # unique across the rubric, and its name across versions
        title: Repositories carry their instructions
        why: An agent that lands in a repository reads its AGENTS.md first; without one it guesses how to build and test.
        points: 20
        measure: { rules: { pack: build, rules: [build.agents-md, build.claude-md], scope: built_repo } }
        bands:
          met: { min: 95 }
          partial: { min: 80, earns: 0.5 }
        action: Add an AGENTS.md at the root of each repository that lacks one, and fold any CLAUDE.md into it.
        effort: S                # S, M, or L
        refs: [baseline/build]   # optional: lines, records, or documents behind it
      - id: self-describing
        title: Apps describe themselves
        why: The catalog knows a service only from the file beside it; an app without one is invisible to every reader.
        points: 20
        measure: { rules: { pack: build, rules: [build.self-describing] } }
        bands:
          met: { min: 90 }
          partial: { min: 60, earns: 0.5 }
        action: Add an orrery.yaml beside every app a repository runs.
        effort: M
        refs: [baseline/build]
  - id: catalog
    title: Catalog
    weight: 30
    criteria:
      - id: apps-owned
        title: Apps are owned
        why: An app nobody answers for has nobody to page and nobody to fix it.
        points: 20
        measure: { tier: { pack: catalog, at_least: owned } }
        bands:
          met: { min: 90 }
          partial: { min: 70, earns: 0.5 }
        action: Give every live app an owner and a classification in the catalog.
        effort: M
        refs: [baseline/catalog.described]
      - id: stale-apps
        title: No app goes unseen
        why: An app the catalog has not seen in a month is either gone or unwatched.
        points: 10
        measure: { query: { id: unseen-apps, value: count } }
        bands:
          met: { max: 0 }
          partial: { max: 3, earns: 0.5 }
        action: Retire or reconnect every app the unseen-apps query lists.
        effort: S
  - id: enforcement
    title: Enforcement
    weight: 30
    criteria:
      - id: lines-checked
        title: The standard is checked, not only written
        why: A line no running rule checks is prose; nobody learns when it breaks.
        points: 30
        measure: { coverage: { lines: baseline } }
        bands:
          met: { min: 90 }
          partial: { min: 60, earns: 0.5 }
        action: Turn on a pack for every line of the standard that no running rule checks.
        effort: L
        refs: [baseline]
changes:                         # newest first; one entry for every version up to version
  - { version: 2, date: 2026-12-01, what: "Unseen apps count by the unseen-apps query, worth 10 points; owned apps drop to 20.", record: PLAT-0002 }
  - { version: 1, date: 2026-11-01, what: The first version., record: PLAT-0001 }
```

A measure is exactly one of six:

| Measure | Reads | Value |
|---|---|---|
| `rules: { pack, rules, scope }` | Every subject the named rules of one pack apply to, inside the pack's `scope` when named | The share that passes them all, in percent |
| `rules: { rules, in: { pack, scope } }` | With no `pack`: every subject any named rule applies to, of any pack, the packs sources bring included, inside one pack's scope when `in` names it | The share that passes every named rule that judges it, in percent |
| `tier: { pack, at_least }` | Every subject of a tiered pack | The share at that tier or above |
| `coverage: { lines, area }` or `coverage: { lines, refs }` | The lines of a built-in set (`baseline`) or of the edition in force (`edition`): in one `area` when named, or exactly the lines `refs` names, in its order | The share that at least one counted rule checks |
| `query: { id, value }` | A saved query of the catalog, read by the `orrery` source's `queries` | Its row count (`count`), or a column of its first row |
| `subjects: { kind, in: { pack, scope } }` | Every subject of one kind, inside one pack's `scope` when `in` names it, against every counted rule of every pack that judges the kind | The share that passes them all, in percent |
| `value: { kind, fact, in, credit: { floor, target } }` | Every subject of one kind, inside one pack's scope when `in` names it, graded on the number a source wrote at `fact` | The average grade, in percent |

`rules`, `subjects`, and `value` take `weight` to weigh each subject by
one of its fields ([below](#graded-weighted-and-read)).

A rubric whose categories are not the standard's areas, such as one per
document of the standard, names each criterion's lines with `refs`:

```yaml
measure: { coverage: { lines: edition, refs: [PLAT-2005, PLAT-2048] } }
```

A named line the set holds counts as any line: checked when a counted
rule that runs on the board checks it. A named line the set does not
hold, one the standard wrote down that is not yet a position of the
edition, counts as a line no rule checks: it fails, as
`{ "kind": "line", "key": "PLAT-2048" }` in the reading's `failing`, and
the reading's `unheld` says how many named lines the set does not hold.
`refs` beside `area` is refused, and so are refs that are empty or name a
line twice. The refs are part of the criterion's fingerprint, so changing
them is a `rubric` move.

A `subjects` measure asks whether a subject is built right across every
pillar: it passes only when nothing anywhere fails on it and nothing that
applies to it went unread. It reads every counted rule that judges the
kind and runs on the board: the estate's packs and the packs sources
bring alike, such as Azure Policy's, Advisor's, Defender's, and the
resiliency library's. A rule that applies and fails, unwaived, fails the
subject; one that applies and had no data leaves it unread, which counts
as not passing; a failure under a valid waiver passes, as the judge
counts it; and a rule out of its scope or skipped does not count at all.
`in` evaluates the scope as the pack does, with the pack's parameters; a
subject no counted rule applies to is in no count, as in the judge's. The
reading names the failing and unread subjects, so the diff and the
actions work as for `rules`, and its `rules` are the rules that hold a
covered subject back, with the open findings on the covered subjects.
With no counted rule judging the kind, or no subject in the scope, it is
`unknown`:

```yaml
measure: { subjects: { kind: azure_resource, in: { pack: azure, scope: production } } }
```

A share counts the subjects no source could judge as not passing, since
no data is never a pass. A measure nothing could read is `unknown`: it
earns no points, it is never zero, and it lowers the score's `evidence`,
the share of the rubric's points whose measure was read. A rubric with
`unread: excluded` leaves it out of the score instead
([below](#graded-weighted-and-read)). A band names
`min`, `max`, or both, inclusive. `met` earns every point; `partial`
earns the share `earns` gives, above 0 and below 1; anything else is
`missing`. With `better: lower` the total counts the points lost instead.

A rubric is refused, whole, when it breaks a rule of the format: a weight
its criteria do not add up to, weights that miss `max`, a measure that is
not exactly one of the six, a band with no bound, bands beside credit, an
id used twice, or a version the change log lacks. It is refused too when
it names what the board does not judge: a pack, a rule, a scope, a tier,
a set of lines, or a kind of subject no pack judges. A rubric with
`unread: excluded` may name a pack, or a rule of no pack, that the board
does not run yet: it reads not read until a pack brings it, and a rule or
scope written wrong in a pack the board runs is still refused.

### Graded, weighted, and read

Every field here is optional, and a rubric that names none scores exactly
as before. This one is
[`deploy/kubernetes/packs/rubrics/reliability.yaml`](deploy/kubernetes/packs/rubrics/reliability.yaml),
cut short:

```yaml
rubric: reliability
title: Reliability outcomes
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
unread: excluded                 # counted (the default) or excluded
flag_below: 60                   # optional: flag a category or part under this evidence; 60 when left out
provisional:                     # optional: the score is provisional while either holds
  evidence_below: 80             # its evidence is under 80%
  when: { query: { id: untiered-apps, value: count } }   # or { subjects: { kind, in: { pack, scope } } }
categories:
  - id: ownership
    title: Ownership
    weight: 30
    criteria:
      - id: apps-owned
        title: The apps that matter most are owned and have a runbook
        why: A critical app nobody answers for is the outage nobody can fix.
        points: 30
        measure:
          rules:
            pack: catalog
            rules: [app.no-owner, app.no-runbook]
            scope: live_app
            weight: { field: app.tier, values: { Critical: 4, High: 3, Standard: 2, Low: 1 }, default: 3 }
        credit: { floor: 50, target: 95 }     # in place of bands
        action: Give every live app an owner and a runbook, the critical ones first.
        effort: M
  - id: build
    title: Built right
    weight: 30
    criteria:
      - id: repos-built-right
        title: Repositories pass every pack that judges them
        why: A repository counts once, across every pack.
        points: 30
        measure:
          rules:
            rules: [build.agents-md, delivery.makefile, repo.branch-protection]
            in: { pack: build, scope: built_repo }
        bands:
          met: { min: 90 }
          partial: { min: 70, earns: 0.5 }
        action: Fix what fails on each repository someone builds from.
        effort: M
  - id: delivery
    title: Delivery
    weight: 40
    criteria:
      - id: error-rate
        title: Services keep their error rates low
        why: People feel an error rate.
        points: 20
        measure:
          value:
            kind: service
            fact: slo.error_rate               # a dotted path into a fact a source writes
            credit: { floor: 10, target: 1 }   # each service: all at 1 or under, none at 10 or over
        action: Bring each service's error rate to 1% or under.
        effort: L
      - id: lead-time
        title: A change reaches production quickly
        why: A long lead time is risk held back.
        points: 20
        measure: { query: { id: lead-time, value: days } }
        credit: { floor: 14, target: 1 }       # lower is better: floor above target
        action: Cut the steps between a merge and production.
        effort: M
```

**Graded credit.** `credit: { floor, target }` takes the place of
`bands`: a measure at or past `floor` earns nothing, one at or past
`target` earns every point, and one between earns in proportion. A
`floor` above its `target` reads lower as better, as for minutes or days.
At every point the state is met, at none missing, and between partial.
A criterion names bands or credit, never both.

**Weighted subjects.** `weight: { field, values, default }` on a `rules`,
`subjects`, or `value` measure weighs each subject by one of its fields,
`field` a dotted path into its facts. A subject weighs what `values` gives
its field's value, or `default` (1 when left out) when it has no value or
one `values` does not name. A subject of a kind none of whose subjects
carries the field, nor missed it, weighs 1. The share is the weight of the
subjects that pass over the weight of all of them, those with no data
included. The reading carries `weights` (`pass`, `fail`, `unknown`) and
`weighed`, each subject with its weight, so a weight that moves is told
from the estate.

**One count across packs.** A `rules` measure with no `pack` names rules
of any packs, the ones sources bring included, and `in` names one pack's
scope in place of `scope`. A subject passes only when it passes every
named rule that judges it; one a named rule judges with no data does not
pass; and one no named rule applies to is outside the count.

**A subject graded on its own value.** A `value` measure reads a number
per subject from `fact`, grades each subject between its `credit`'s
bounds, and averages the grades, by `weight` when it is named. A subject
with no number earns nothing and lowers the evidence; one whose grade is
below full is failing, so the diff names it. A value measure with
neither bands nor credit earns its average in proportion; it may name
either, over the average in percent.

**Read, not read, not applicable.** With `unread: excluded`:

- A criterion nothing reads (its pack, rule, saved query, or fact not in
  place yet, or no subject of it judged) is **not read**: out of both the
  points earned and the points read. Its state is `unknown`, with
  `not_read: true` beside it, and every reader shows it as `not_read`
  (the catalog, the Scores view, `trellis once`); a rubric that counts
  what is unread shows its unknown criteria as `unknown`. An aggregate's
  criterion is not read when its part leaves it out, or when the
  aggregate itself excludes what is unread.
- A criterion whose subject set is empty, such as one scoped to subjects
  a record names when none do, is **not applicable**: out of the score
  and out of the evidence. Its state is `not_applicable`.
- The score is the points earned over the points read, scaled to `max`,
  and its evidence is the points read over the points that apply. With
  nothing read it earns nothing.

Every score carries `earned`, `read`, and `applicable`, in points, and
so does each category; with `unread: counted` every point applies and
the total is the points earned, as before. A category or a part whose
evidence is under `flag_below` is `flagged`, in either way.

**Provisional.** `provisional` marks the score `provisional`, with
`provisional_why`, while its evidence is under `evidence_below` or while
`when` counts any subject: a saved query's number above 0, or any subject
of `kind` inside the named pack scope (a scope such as
`untiered: '!has(app.tier)'`). A `when` that cannot be read holds, since
the score cannot be called settled. An aggregate's part carries its own
flag, as `part.provisional`.

### Its cases

Each criterion has a failing, a passing, and a no-data reading, as each
rule has its fixtures. A share's reading is its counts, a query's is
`value`, and an empty one covers nothing, which reads unknown in a rubric
that counts what is unread:

```yaml
# rubrics/testdata/platform.yaml
criteria:
  agents-md:
    fail: { pass: 7, fail: 3 }     # 70%: missing, or partial, never met
    pass: { pass: 20, fail: 0 }    # 100%: met
    nodata: {}                     # unknown
  stale-apps:
    fail: { value: 2 }
    pass: { value: 0 }
    nodata: {}
```

A rubric with `unread: excluded` gives each criterion five cases: `fail`
(missing or partial), `pass` (met), `nodata` (subjects in scope that no
source judged: unknown), `na` (an empty set: not applicable), and
`unread` (nothing reads it: unknown). A query, or a coverage of named
lines, always covers something, so it has no `na`. `subjects` gives
subjects one by one, for a weighted share or a value measure: each with
its `state` (`pass`, `fail`, `unknown`) in a share or its `value` in a
value measure (none for no data), and its weight as `weight`, or as the
value of the weight's `field` (`""` for none), or, with neither, as a
subject of a kind without the field. `scores` are cases of the whole
rubric: the case each criterion reads (its `pass` case when left out),
what `when` counts, and the `total`, `evidence`, `provisional`, `fix`,
and `measure` lists it must give:

```yaml
# rubrics/testdata/reliability.yaml
criteria:
  apps-owned:
    fail:                                # 4 of 8 by weight: nothing
      subjects:
        - { state: pass, field: Critical }
        - { state: fail, field: High }
        - { state: fail }                # a kind without the field weighs 1
    pass: { subjects: [{ state: pass, field: Critical }, { state: pass, field: Low }] }
    nodata: { unknown: 3 }
    na: {}
    unread: {}
  error-rate:
    fail: { subjects: [{ value: 0.5 }, { value: 5.5 }, {}] }   # 1 + 0.5 + 0 of 3
    pass: { subjects: [{ value: 0.2 }, { value: 1 }] }
    nodata: { subjects: [{}, {}] }
    na: {}
    unread: {}
scores:
  - name: error rates not read yet, and an app has no tier
    criteria: { error-rate: unread }
    when: 1
    total: 100                           # earned over read: 80 of 80
    evidence: 80
    provisional: true
    measure: [error-rate]
```

`trellis test -packs-dir <dir>` runs them beside the packs' fixtures, and
an install runs them before an edition takes the rubric. Offline, the
test holds each measure to the built-in sets and every pack the folder
could switch on. What only an install knows it leaves to the install,
and prints as `left to install`: a coverage of the `edition`, whose lines
come from the hub, a pack no pack file holds, which a source must
bring, and a kind a `subjects` measure reads that no pack file judges,
which a pack a source brings must judge.

### How an edition pins one

With a standard, an edition pins a rubric as it pins a pack: the
rubric's id as `pack`, its version as text, the `sha256:` of the file's
bytes, origin `estate`, and no parameters. `trellis rubric pin` prints the
pin:

```console
$ trellis rubric pin packs/rubrics/platform.yaml
{
  "hash": "sha256:b059f26ef03062732c65c27ee47a4c18c2e834add92daf4723a82b77c66f2c52",
  "on": true,
  "origin": "estate",
  "pack": "platform",
  "version": "2"
}
```

Only a pinned rubric is scored; one pinned `on: false` is not. A pin whose
version or hash the file does not match, a rubric whose cases fail, or
one that names what the edition does not judge refuses the edition, and
the one in force stays. The kept bundle holds the rubrics, so a start on
a kept edition scores them too. With no standard, every rubric in
`rubrics/` is scored, or only those `packs.rubrics` names, as `packs.on`
names the packs; `rubrics: []` scores none. A run in a pipeline on the
board's packs folder names none, or only those its sources can read, so
a rubric that reads the edition or a source's pack does not refuse it.
With a standard, `packs.rubrics` is refused: the edition pins them.

### What a pass gives

Each pass scores every rubric into a day: its score, what moved since the
score kept for the day before, and the ranked actions. The last pass of a
day replaces that day's score. With `history`, one score a rubric a day is
kept in the `scores` table for `retention_days`; with none, the board
keeps them in its process from its start. A score is a pure function of
the pass, the rubric, and the exceptions the judge applied: the same
inputs give the same bytes.

Each move in the diff names its cause:

- `estate`: what the measure covers changed, such as a subject that now
  fails, or one that no longer does. The move lists them, `worse` and
  `better`. Its `why` names only what happened (`2 now fail`, `1 no
  longer fail`), and says how the measure moved, from and to, where the
  counts alone point the other way from the change (`1 now fail; the
  share that passes went from 50% to 80%`) or where nothing was named.
- `evidence`: only what could be read changed. A source went unknown or
  came back, or subjects could not be judged (`unread`) or could again
  (`read`), said as `53 could not be judged` or `17 could be judged
  again`. A criterion read where it was not the day before, the first
  reading included, is always `evidence`, never `estate`.
- `record`: only the weights of its subjects moved, because the field a
  share weighs by, such as a subject's tier, was recorded or changed. The
  move lists them as `reweighed`. A move where subjects also now fail or
  no longer do is `estate`, and still lists them. A criterion whose
  scope came to hold subjects, or came to hold none, moved because of the
  estate.
- `rubric`: the new version adds, drops, or measures the criterion
  another way, by the fingerprint of its points, measure, and bands.

The actions are two lists, ranked apart, each action marked with its
`kind`. `actions` are the fixes: every criterion read and not met, the
largest gain first, then the smallest effort, then the id. `measure` are
the criteria nothing reads, the most evidence first (`evidence_gain`, how
far reading and meeting it raises the evidence), then the smallest
effort, then the id. Each carries its what-if, the total with that
criterion met, scored by the same code from the same readings, and the
rules and open findings behind it. A criterion that does not apply is in
neither. `top` is the first five fixes together: their criteria, their
gain, and the total with all five met.

### The document-sync rule

`trellis rubric render` writes a rubric's document as Markdown pages: how
scoring works, a page per category with every criterion, and the change
log. A coverage criterion lists its lines, and marks each line it names
that the set does not hold: the built-in sets' lines always, and the
edition's with `-config` naming a settings file with a standard; lines
that were not read are said, never guessed. Every page says it is
generated and starts with a marker that names
the rubric, its version, and its hash,
`<!-- trellis rubric platform v2 sha256:... -->`:

```console
$ trellis rubric render -out docs/rubric packs/rubrics/platform.yaml
docs/rubric/index.md
docs/rubric/delivery.md
docs/rubric/catalog.md
docs/rubric/enforcement.md
docs/rubric/changes.md
```

Publish the pages into the rubric's `document` in Vantage, with a doc view
that names them. Each pass the standard's reader reads that document's
pages, the index first, and writes a `rubric` subject keyed by the
rubric's id with fact `rubric`: `id`, `version`, `document`,
`document_version`, the version the marker gives (0 with no marker), and
`page`. The built-in `rubrics` pack's `rubric.document` rule fails a
document that carries another version, or none, and says to render it
again; a document that cannot be read is no data. The baseline set's line
`rubrics.synced` is checked by it.

### In the catalog

The Orrery sink writes each score when the estate names the rubric roles:

```yaml
sinks:
  orrery:
    write:
      assessment: plat_assessment                    # one per rubric and subject
      assessment_category: plat_assessment_category  # one per category
      assessment_criterion: plat_assessment_criterion  # one per criterion
      rubric: plat_rubric                            # one per version of each rubric
    rubric_scorecards:                               # optional: a scorecard per rubric
      id: "trellis_rubric_{rubric}"                  # the default
      link: "https://catalog.example.test/scorecards/{id}"   # where a person reads it
```

None is written unless named, and `rubric_scorecards` needs
`assessment`. They are written under scope `trellis-rubrics`, so an
assessment that leaves leaves the hub. The blueprints are in
[`blueprints.yaml`](blueprints.yaml); other tools may write the same four.

- **assessment**, keyed `<rubric>/<kind>/<key>`: `score`, `max`,
  `better`, `weakest`, `evidence`, `provisional`, `rubric_version`, `rubric_hash`,
  `last_scored`, `change_1d`, `checks` (each criterion by id: `pass`
  when met, `fail` when partial or missing, `unknown` when it had no
  data, `not_read` when its rubric leaves it out of the score, and
  `not_applicable` when nothing is in its scope; the scorecard reads it),
  `owner`, and links to the
  `board`, the `document`, the `scorecard`, and the `report`. Its
  `history` keeps the score for 730 days and `trend` draws it weekly over
  104 weeks; `version_history` and `version_trend` mark each new version
  on the same time line. It links to its subject, its owner, and its
  rubric version.
- **assessment_category**, keyed `<assessment>/<category>`: `points`,
  `max`, `evidence`, `flagged`, `worst`, and its own history and trend. An
  aggregate's category is a part: it adds `part`, `part_version`,
  `part_score`, `part_max`, and `part_scored`, and links to the part's own
  assessment through `part` when the pass scored the part on its own.
- **assessment_criterion**, keyed `<assessment>/<category>/<criterion>`
  (`<assessment>/<part>/<criterion>` for an aggregate's):
  `state` (`met`, `partial`, `missing`, `unknown`, `not_read`, or
  `not_applicable`, as the checks map has it), `points`, `max`, `lost`,
  `gain`, `action_kind` (`fix` or `measure`, when it is not met),
  `evidence`, `measure` and
  `unit` (none when unknown, with `reason`), `action`, `effort`, `refs`,
  `rule`, `findings`, and, for an aggregate's, `part`.
- **rubric**, keyed `<rubric>@v<version>`: one per entry of the change log,
  with `changed`, `released`, `record`, `document`, and `current`; only
  the current version carries its `hash`.

A rubric's scorecard filters the assessments to its rubric, and its one
level, `Met`, has a rule per criterion that reads the criterion's check:
`fail`, `unknown`, and `not_read` hold an assessment below Met, and a
`not_applicable` criterion is left out, so neither a criterion that does
not apply nor one not read ever counts as passing. A catalog that reads
`not_read` as no data needs Orrery 3.88 or later; an older one leaves it
out, as it does `not_applicable`.

### The API

The board serves the scores on the session port, behind the sign-in, and
on the machine door to the callers `machine.callers` names, by token
only:

| Route | Answers |
|---|---|
| `GET /v1/rubrics` | `{refreshed_at, rubrics: [day]}`, every rubric's day |
| `GET /v1/rubrics/{id}` | `{refreshed_at, score, diff, actions, document, history: {since, days, scores: [score]}}`, the last 7 days |
| `GET /v1/rubrics/{id}/score` | `score` |
| `GET /v1/rubrics/{id}/diff` | `diff` |
| `GET /v1/rubrics/{id}/actions` | `actions` |
| `GET /v1/rubrics/{id}/history?days=` | `{since, days, scores}`, from 1 to 731 days |

A rubric the board does not score is `404`; a history it cannot read is
`503`. A criterion's `reading` says, when it is unknown, why (`reason`)
and what would read it (`needs`): `check` when no rule, pack, scope,
tier, or set the board judges with reads it, `source` when what it reads
was not read, and `part` for an aggregate's part the rubrics in force do
not score. The shapes:

```json
{
  "score": {
    "rubric": "platform", "title": "Platform build", "version": 2, "hash": "sha256:...",
    "better": "higher", "max": 100, "subject": { "kind": "organization", "key": "acme" },
    "day": "2026-12-02", "at": "2026-12-02T09:00:00Z",
    "total": 65, "evidence": 100, "weakest": "enforcement",
    "earned": 65, "read": 100, "applicable": 100, "flag_below": 60,
    "categories": [{ "id": "delivery", "title": "Delivery", "max": 40, "points": 30, "evidence": 100,
                     "earned": 30, "read": 40, "applicable": 40, "worst": "self-describing" }],
    "criteria": [{
      "id": "agents-md", "category": "delivery", "title": "Repositories carry their instructions",
      "state": "met", "measure": 96, "unit": "%", "max": 20, "points": 20, "lost": 0, "evidence": 100,
      "reading": { "known": true, "value": 96, "pass": 24, "fail": 1, "unknown": 0,
                   "failing": [{ "kind": "repository", "key": "acme/web" }],
                   "rules": ["build.agents-md", "build.claude-md"], "findings": 1 },
      "digest": "1f0c..."
    }]
  },
  "diff": {
    "rubric": "platform", "from": "2026-12-01", "to": "2026-12-02", "from_version": 2, "to_version": 2,
    "from_total": 75, "to_total": 65, "change": -10,
    "moves": [{
      "criterion": "self-describing", "category": "delivery", "title": "Apps describe themselves",
      "cause": "estate", "from": { "state": "met", "measure": 92, "points": 20 },
      "to": { "state": "partial", "measure": 80, "points": 10 }, "change": -10,
      "worse": [{ "kind": "repository", "key": "acme/api" }], "why": "1 now fail"
    }]
  },
  "actions": {
    "rubric": "platform", "version": 2, "total": 65,
    "actions": [{
      "criterion": "lines-checked", "category": "enforcement", "kind": "fix", "title": "The standard is checked, not only written",
      "state": "partial", "action": "Turn on a pack for every line of the standard that no running rule checks.",
      "effort": "L", "refs": ["baseline"], "findings": 0, "gain": 15, "what_if": 80
    }],
    "measure": [],
    "top": { "criteria": ["lines-checked", "apps-owned", "self-describing"], "gain": 35, "what_if": 100 }
  },
  "document": "https://vantage.example.org/w/acme/platform-rubric"
}
```

A score of a rubric with `unread: excluded` adds `"unread": "excluded"`;
a provisional one adds `"provisional": true` and `provisional_why`, and a
category under `flag_below` adds `"flagged": true`.

The board's Scores view shows each rubric: its score, marked when it is
provisional, its evidence beside it, its weakest category, and how many
fixes and measures are left; each category with its evidence, flagged
when low; what moved since the day before; and the two lists, what to fix
and what to measure, each ranked apart with its what-ifs, and the top
five fixes. `trellis once` prints each rubric's total, whether it is
provisional, each flagged category, each criterion, each fix, and each
measure.

### Aggregates

An estate that scores each pillar with a rubric of its own (identity,
infrastructure, network, data, observability), each versioned, documented,
owned, and scored on its own, scores the whole platform with one more: an
aggregate, whose `parts` are other rubrics, each worth a weight, in place
of categories. This one is
[`deploy/kubernetes/packs/rubrics/estate.yaml`](deploy/kubernetes/packs/rubrics/estate.yaml),
over the platform rubric above and two more beside it:

```yaml
rubric: estate
title: The whole platform
about: >
  One score of Acme's platform, weighed from each pillar's own rubric.
version: 1
better: higher
max: 100                              # the parts' weights add up to it
subject: { kind: organization, key: acme }
owner: { kind: team, key: platform }
document: acme/estate-rubric
parts:                                # in place of categories: each part is another rubric
  - rubric: platform                  # a rubric's id, in the same rubrics/ folder
    weight: 50                        # above 0
    about: The build is half of what the platform is.   # optional
  - rubric: security-posture          # lower is better: it earns what it did not lose
    weight: 30
  - rubric: api-design
    weight: 20
changes:
  - { version: 1, date: 2026-12-23, what: "The first version: platform 50, security posture 30, API design 20." }
```

A rubric names `categories` or `parts`, never both. A part names itself,
twice, or with no weight, and weights that miss `max`, refuse the file.

**How a part earns its weight.** A part earns its weight times its score
over its max, in proportion, never banded: `platform` at 63 of 100 earns
31.5 of its 50. A part whose `better` is `lower` is flipped, never
refused: it earns its weight times the share of its max it did not lose,
so `security-posture` at 6 of 20 earns 30 × 14/20 = 21. An aggregate
whose own `better` is `lower` counts against it what each part did not
earn. The score's evidence is the parts' evidence, weighed by their
weights. A part that is not scored (pinned `on: false`, or not in
`packs.rubrics`) is unknown: its criteria read unknown, it earns nothing,
and its evidence is 0. A part whose criteria no source could read earns
nothing for them, as in any rubric.

**An aggregate that excludes what is unread.** With `unread: excluded`
an aggregate scores the sum of each part's weight times its earned share
over the sum of each part's weight times its read share, scaled to `max`,
where a part's earned and read shares are its `earned` and `read` over
its `applicable` points; its evidence is the sum of weight times read
share over the weights of the parts that apply. A part not read at all is
out of the score, and a part nothing applies to is out of both. Its parts
may count or exclude what is unread, each scored its own way. Its cases
may give a part's evidence as `read`, in percent (all of it when left
out), and `when` and `provisional` as a rubric's score cases do.

**What it gives.** The aggregate is scored from the same pass by the same
code: each part is settled as its own rubric from its readings and weighed
in, so its score never drifts from the parts'. Its categories are its
parts, each with `points`, `max` (its weight), `evidence`, `worst` (the
criterion that loses the most), and `part`: the part's `rubric`,
`version`, `hash`, `better`, `max`, `subject`, its own `total`, and
`scored`. Its criteria are the parts' criteria, named
`<part>/<criterion>`, with `part` (`platform@v2`; `outer@v1/inner@v3` when
parts nest), and their points, max, and lost scaled into the aggregate.

- **The diff** is the parts' moves, each named by its part (`category`
  and `part`), with the cause the part gives it and its points scaled in.
  A new version of a part that adds, drops, or measures a criterion
  another way is a `rubric` move (`security-posture@v2 measures or weighs
  it another way`); one that leaves a criterion be leaves it be. A new
  weight of the aggregate's own is a `rubric` move of each criterion of
  the parts it reweighs (`v2 weighs it another way`), and a part it adds
  or drops adds or drops each of its criteria.
- **The actions** are the parts' actions, each with its `part`, its gain
  and what-if scaled into the aggregate by scoring it again with the
  criterion met, never by sums by hand, ranked across every part. `top`
  is the first five together, as in any rubric.
- **History** keeps one aggregate score a day, as any rubric's, and the
  API answers it at the same routes in the same shape.

**Its cases** are the parts' totals, never criteria: each case gives some
parts' totals, in the part's own points and way, and the total the
aggregate must give; `evidence` is optional. A part a case leaves out is
not scored. Every part is named by at least one case, and a total outside
0 to its part's max is a problem:

```yaml
# rubrics/testdata/estate.yaml
cases:
  - name: every part at its best
    parts: { platform: 100, security-posture: 0, api-design: 10 }
    total: 100
    evidence: 100
  - name: platform at 63, six points of security open, interfaces half shaped
    parts: { platform: 63, security-posture: 6, api-design: 5 }
    total: 62.5                       # 50 x 63/100 + 30 x 14/20 + 20 x 5/10
    evidence: 100
  - name: api design not scored
    parts: { platform: 80, security-posture: 20 }
    total: 40
    evidence: 80
```

`trellis test` binds each aggregate to its parts in the folder: a part
the folder does not hold, or parts that come back to the aggregate
(`estate > infra > estate`), are problems, beside its cases. Parts may
nest: an aggregate may be a part of another.

**Pinning.** An edition that pins the aggregate pins every part, on or
off, each by its own version and hash; an install refuses an edition that
does not. A part pinned off reads unknown. Changing a part re-pins only
the part; changing a weight is a new version of the aggregate, pinned
again.

**Its document.** `trellis rubric render` of an aggregate reads its parts
from the folder beside its file and writes two pages: `index.md`, how it
is scored and a table of its parts, each with its weight, its max, its
way, and a link to the part's own document (`/w/<workspace>/<document>`,
on the hub the page is read on), and `changes.md`, the change log. Both
carry the marker, so the `rubric.document` rule holds the aggregate's
document to its version as it does any rubric's.

**In the catalog** the aggregate is one more assessment: a category per
part, linked to the part's own assessment, and the parts' criteria, scaled
in, under it, so its own scorecard has a rule per part criterion, each
reading `checks["<part>/<criterion>"]`.

## Its own telemetry

JSON logs on stdout with `trace_id`; OTLP spans per pass and per source;
metrics `trellis.findings` by rule, pack, severity, and kind,
`trellis.findings.overdue` by rule, pack, and severity, `trellis.waived`,
`trellis.rule.results` by rule, pack, and status (pass, fail, nodata, na,
waived), `trellis.conformant` for the estate and each pack,
`trellis.source.facts` by source and state (missed, carried; a place a
source could not read counts as missed), `trellis.pack.verdict` and `trellis.pack.subjects`,
`trellis.verdict` and `trellis.subjects` per kind, `trellis.pillar.verdict`
per pillar, `trellis.source.run` by source and outcome,
`trellis.source.duration`, `trellis.refresh.age`, `trellis.push`,
`trellis.browser.batches`,
`trellis.judgments` by outcome (`no_one`, `people`, `refused`, `failed`),
`trellis.judge.duration`, `trellis.standard.install` by outcome
(`installed`, `refused`, `unread`, `kept`),
`trellis.build_info`, `http.server.request.duration`, and the process's
`process.cpu.time` and `process.memory.usage`. A rule that does not count
yet, drafted or announced, is never in a finding count. At start, trellis
logs every rule that reads a fact no configured source writes. The page reports browser telemetry as `trellis-web` through
`POST /api/telemetry`.

## Its place in the catalog

trellis never writes itself into a catalog. Its `orrery.yaml` says what
this repository builds: the service `github/orchard-suite/trellis/cmd/trellis`,
the APIs it calls, its logo, and the `fields` and `relations` that place
it. The forge reader of an estate that reads this repository writes that
service and its APIs, so an estate that runs trellis without reading this
repository does not list it.

## Deploying

`deploy/kubernetes/` is a base any estate starts from: a namespace, a
read-only cluster role, the deployment, the two services, an example
`config.yaml` with the estate's positions, a cloud source, a webhook sink,
and a waiver file, and an example pack of the estate's own with its
fixtures and a `tuning.yaml` that narrows its scope. Copy it, change the
config and the packs, create the Secret `trellis-secrets` with the values
the config names, and put a sign-in proxy in front of the Service
`trellis`. `deploy/orrery-catalog/model/trellis.yaml` is the catalog import above.
The image is `ghcr.io/orchard-suite/trellis:<version>`.
