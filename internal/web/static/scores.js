// The Scores view: one panel per rubric the board scores, from
// /v1/rubrics: the total, each category, what moved since the day before
// and why, and every criterion not met, the largest gain first, each with
// the score it would bring.
import { el, num, plural, meter, empty, pctOf } from './ui.js';
import { head, panel } from './views.js';

const STATE_WORDS = { met: 'Met', partial: 'Partial', missing: 'Missing', unknown: 'Unknown' };
const CAUSE_WORDS = { estate: 'The estate changed', evidence: 'The evidence changed', rubric: 'The rubric changed' };
const LEVEL = { met: 'lv-green', partial: 'lv-amber', missing: 'lv-red', unknown: 'lv-grey' };

const pts = (v) => (Math.round(v * 100) / 100).toLocaleString('en-US');
const signed = (v) => (v > 0 ? '+' : '') + pts(v);

function tile(label, value, foot, tip) {
  const t = el('div', 'tile', [el('span', 'caps', label), el('div', 'value', value), foot ? el('div', 'foot', foot) : null]);
  if (tip) t.dataset.tip = tip;
  return t;
}

function stateTag(state) {
  return el('span', 'tag ' + LEVEL[state], STATE_WORDS[state] || state);
}

function categories(s) {
  return el('ul', 'kind-list score-cats', s.categories.map((c) => {
    const li = el('li', '', [el('span', 'k', c.title), meter(s.better === 'lower' ? c.max - c.points : c.points, c.max, s.better === 'lower' ? 'lv-amber' : 'lv-green'), el('span', 'mono n', pts(c.points) + ' / ' + pts(c.max))]);
    li.dataset.tip = pctOf(c.evidence) + ' of its evidence read; worst: ' + c.worst;
    return li;
  }));
}

function moves(d) {
  const diff = d.diff;
  if (!diff.from) return empty('No earlier day', 'What moved shows from the second day scored.');
  if (!diff.moves.length) return empty('Nothing moved', 'Every criterion stands as it did on ' + diff.from + '.');
  return el('ul', 'd-list score-moves', diff.moves.map((m) => {
    const names = [...(m.worse || []).map((t) => 'now fails: ' + t.key), ...(m.better || []).map((t) => 'now passes: ' + t.key), ...(m.unread || []).map((t) => 'unread: ' + t.key), ...(m.read || []).map((t) => 'read again: ' + t.key)];
    const li = el('li', '', [
      // An aggregate's move names the part it comes from.
      el('div', 'sm-head', [el('b', '', m.title), ...(m.part ? [el('span', 'tag', m.category)] : []), el('span', 'tag', CAUSE_WORDS[m.cause] || m.cause), el('span', 'mono ' + (m.change < 0 ? 'down' : 'up'), signed(m.change))]),
      el('p', 'faint', m.why),
    ]);
    if (names.length) li.dataset.tip = names.slice(0, 12).join('; ') + (names.length > 12 ? '; and ' + (names.length - 12) + ' more' : '');
    return li;
  }));
}

function actions(d) {
  const a = d.actions;
  if (!a.actions.length) return empty('Every criterion is met', 'There is nothing to win back.');
  const rows = [el('div', 'tr th', [el('span', '', 'Do'), el('span', '', 'State'), el('span', '', 'Effort'), el('span', 'r', 'Gain'), el('span', 'r', 'Score after')])];
  a.actions.forEach((x) => {
    const row = el('div', 'tr', [
      el('div', 'r-name', [el('b', '', x.part ? x.category + ': ' + x.title : x.title), el('span', 'clamp', x.action)]),
      stateTag(x.state),
      el('span', 'tag', x.effort),
      el('span', 'mono r', signed(x.gain)),
      el('span', 'mono r', pts(x.what_if)),
    ]);
    if (x.findings) row.dataset.tip = plural(x.findings, 'open finding', 'open findings') + ' on ' + (x.rules || []).join(', ');
    rows.push(row);
  });
  const out = [el('div', 'table score-t', rows)];
  if (a.top) out.push(el('p', 'score-top', 'With the first ' + plural(a.top.criteria.length, 'action', 'actions') + ' done: ' + pts(a.top.what_if) + ' (' + signed(a.top.gain) + ').'));
  return out;
}

function rubricPanel(d) {
  const s = d.score;
  const change = d.diff.from ? signed(d.diff.change) + ' since ' + d.diff.from : 'First day scored';
  const kids = [
    el('div', 'tiles', [
      tile('Score', pts(s.total) + ' / ' + pts(s.max), (s.better === 'lower' ? 'Lower is better. ' : '') + change),
      tile('Evidence', pctOf(s.evidence), 'Of the points, measured', 'A measure no source could read is unknown. It earns nothing and is never counted as zero.'),
      tile('Weakest', (s.categories.find((c) => c.id === s.weakest) || {}).title || s.weakest, 'The least of its weight earned'),
      tile('To do', num(d.actions.actions.length), 'Criteria not met'),
    ]),
    el('div', 'grid-2', [panel('Categories', categories(s)), panel('Since the day before', moves(d))]),
    panel('What to do next', actions(d), { note: 'The largest gain first, then the smallest effort' }),
  ];
  const p = panel(s.title, kids, { note: 'v' + s.version, cls: 'score-panel' });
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
