// The Scores view: one panel per rubric the board scores, from
// /v1/rubrics: the total beside its evidence, whether it is provisional,
// each category with its evidence, what moved since the day before and
// why, and two lists ranked apart: what to fix, the largest gain first,
// and what to measure, the most evidence first, each with the score it
// would bring.
import { el, num, plural, meter, empty, pctOf } from './ui.js';
import { head, panel } from './views.js';

const STATE_WORDS = { met: 'Met', partial: 'Partial', missing: 'Missing', unknown: 'Unknown', not_read: 'Not read', not_applicable: 'Not applicable' };
const CAUSE_WORDS = { estate: 'The estate changed', evidence: 'The evidence changed', rubric: 'The rubric changed', record: 'A record changed' };
const LEVEL = { met: 'lv-green', partial: 'lv-amber', missing: 'lv-red', unknown: 'lv-grey', not_read: 'lv-grey', not_applicable: 'lv-grey' };

const pts = (v) => (Math.round(v * 100) / 100).toLocaleString('en-US');
const signed = (v) => (v > 0 ? '+' : '') + pts(v);

function tile(label, value, foot, tip) {
  const t = el('div', 'tile', [el('span', 'caps', label), el('div', 'value', value), foot ? el('div', 'foot', foot) : null]);
  if (tip) t.dataset.tip = tip;
  return t;
}

// stateTag shows a criterion's state; an unknown one out of the score is
// not read, apart from one that had no data.
function stateTag(x) {
  const state = x.not_read ? 'not_read' : x.state;
  return el('span', 'tag ' + LEVEL[state], STATE_WORDS[state] || state);
}

function categories(s) {
  return el('ul', 'kind-list score-cats', s.categories.map((c) => {
    // A provisional part, or a category whose evidence is under the
    // rubric's floor, says so beside its points.
    const marks = [];
    if (c.flagged) marks.push(el('span', 'tag lv-amber', 'Low evidence'));
    if (c.part && c.part.provisional) marks.push(el('span', 'tag lv-amber', 'Provisional'));
    const li = el('li', '', [
      el('span', 'k', [c.title, ...marks]),
      meter(s.better === 'lower' ? c.max - c.points : c.points, c.max, s.better === 'lower' ? 'lv-amber' : 'lv-green'),
      el('span', 'mono n', pts(c.points) + ' / ' + pts(c.max)),
      el('span', 'mono n faint', pctOf(c.evidence) + ' read'),
    ]);
    li.dataset.tip = pctOf(c.evidence) + ' of its evidence read' + (c.flagged ? ', under ' + pctOf(s.flag_below) : '') + '; worst: ' + (c.worst || 'none');
    return li;
  }));
}

function moves(d) {
  const diff = d.diff;
  if (!diff.from) return empty('No earlier day', 'What moved shows from the second day scored.');
  if (!diff.moves.length) return empty('Nothing moved', 'Every criterion stands as it did on ' + diff.from + '.');
  return el('ul', 'd-list score-moves', diff.moves.map((m) => {
    const names = [...(m.worse || []).map((t) => 'now fails: ' + t.key), ...(m.better || []).map((t) => 'now passes: ' + t.key), ...(m.unread || []).map((t) => 'unread: ' + t.key), ...(m.read || []).map((t) => 'read again: ' + t.key), ...(m.reweighed || []).map((t) => 'weighed anew: ' + t.key)];
    const li = el('li', '', [
      // An aggregate's move names the part it comes from.
      el('div', 'sm-head', [el('b', '', m.title), ...(m.part ? [el('span', 'tag', m.category)] : []), el('span', 'tag', CAUSE_WORDS[m.cause] || m.cause), el('span', 'mono ' + (m.change < 0 ? 'down' : 'up'), signed(m.change))]),
      el('p', 'faint', m.why),
    ]);
    if (names.length) li.dataset.tip = names.slice(0, 12).join('; ') + (names.length > 12 ? '; and ' + (names.length - 12) + ' more' : '');
    return li;
  }));
}

function fixes(d) {
  const a = d.actions;
  if (!a.actions.length) return empty('Nothing to fix', 'Every criterion that was read is met.');
  const rows = [el('div', 'tr th', [el('span', '', 'Do'), el('span', '', 'State'), el('span', '', 'Effort'), el('span', 'r', 'Gain'), el('span', 'r', 'Score after')])];
  a.actions.forEach((x) => {
    const row = el('div', 'tr', [
      el('div', 'r-name', [el('b', '', x.part ? x.category + ': ' + x.title : x.title), el('span', 'clamp', x.action)]),
      stateTag(x),
      el('span', 'tag', x.effort),
      el('span', 'mono r', signed(x.gain)),
      el('span', 'mono r', pts(x.what_if)),
    ]);
    if (x.findings) row.dataset.tip = plural(x.findings, 'open finding', 'open findings') + ' on ' + (x.rules || []).join(', ');
    rows.push(row);
  });
  const out = [el('div', 'table score-t', rows)];
  if (a.top) out.push(el('p', 'score-top', 'With the first ' + plural(a.top.criteria.length, 'fix', 'fixes') + ' done: ' + pts(a.top.what_if) + ' (' + signed(a.top.gain) + ').'));
  return out;
}

function measures(d) {
  const m = d.actions.measure || [];
  if (!m.length) return empty('Every criterion is read', 'There is nothing left to start measuring.');
  const rows = [el('div', 'tr th', [el('span', '', 'Measure'), el('span', '', 'State'), el('span', '', 'Effort'), el('span', 'r', 'Evidence'), el('span', 'r', 'Score if met')])];
  m.forEach((x) => {
    const row = el('div', 'tr', [
      el('div', 'r-name', [el('b', '', x.part ? x.category + ': ' + x.title : x.title), el('span', 'clamp', x.action)]),
      stateTag(x),
      el('span', 'tag', x.effort),
      el('span', 'mono r', '+' + pctOf(x.evidence_gain || 0)),
      el('span', 'mono r', pts(x.what_if)),
    ]);
    rows.push(row);
  });
  return el('div', 'table score-t', rows);
}

function rubricPanel(d) {
  const s = d.score;
  const change = d.diff.from ? signed(d.diff.change) + ' since ' + d.diff.from : 'First day scored';
  const excluded = s.unread === 'excluded';
  const score = tile('Score', pts(s.total) + ' / ' + pts(s.max), (s.provisional ? 'Provisional. ' : '') + (s.better === 'lower' ? 'Lower is better. ' : '') + change, s.provisional ? 'Provisional while ' + (s.provisional_why || []).join('; ') + '.' : null);
  const kids = [
    el('div', 'tiles', [
      score,
      tile('Evidence', pctOf(s.evidence), excluded ? 'Of the points that apply, read' : 'Of the points, measured',
        excluded ? 'A criterion nothing reads yet is out of the score; one with nothing in its scope is out of the score and the evidence.' : 'A measure no source could read is unknown. It earns nothing and is never counted as zero.'),
      tile('Weakest', (s.categories.find((c) => c.id === s.weakest) || {}).title || s.weakest || 'None', 'The least of its weight earned'),
      tile('To do', num(d.actions.actions.length) + ' + ' + num((d.actions.measure || []).length), 'To fix, and to measure'),
    ]),
    el('div', 'grid-2', [panel('Categories', categories(s)), panel('Since the day before', moves(d))]),
    panel('What to fix', fixes(d), { note: 'The largest gain first, then the smallest effort' }),
    panel('What to measure', measures(d), { note: 'The most evidence first, then the smallest effort' }),
  ];
  const p = panel(s.title + (s.provisional ? ' (provisional)' : ''), kids, { note: 'v' + s.version, cls: 'score-panel' });
  if (d.document) {
    const a = el('a', 'link', 'Read the rubric');
    a.href = d.document;
    a.target = '_blank';
    a.rel = 'noopener';
    p.querySelector('.panel-head').append(a);
  }
  return p;
}

export function scoresView(ctx) {
  const days = (ctx.scores && ctx.scores.rubrics) || [];
  const out = [head('Scores', plural(days.length, 'rubric', 'rubrics') + ' scored on every refresh')];
  if (!days.length) {
    out.push(empty('No rubric is scored', 'A rubric in the packs folder, pinned by the standard, is scored on every refresh.'));
    return out;
  }
  days.forEach((d) => out.push(rubricPanel(d)));
  return out;
}
