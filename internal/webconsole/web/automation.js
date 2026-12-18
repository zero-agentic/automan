import { useEffect, useState } from './vendor/hooks.mjs';
import { html, t, act, get, useData } from './lib.js';
import { Icon } from './icons.js';

const enc = encodeURIComponent;
// PAGE is how many tasks a page of activity holds (activityPage).
const PAGE = 50;
const when = (at) => (at ? new Date(at).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }) : '');

// Targets picks phones, or a group.
function Targets({ phones, groups, target, setTarget }) {
  const online = phones.filter((p) => p.status !== 'offline');
  const pick = (id) => {
    const cur = target.phones ?? [];
    setTarget({ phones: cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id] });
  };
  return html`
    ${groups.length > 0 && html`<div class="chips">${groups.map((g) => html`
      <button class=${'chip' + (target.group === g.id ? ' on' : '')} onClick=${() => setTarget(target.group === g.id ? { phones: [] } : { group: g.id })}>${g.name}</button>`)}</div>`}
    ${!target.group && html`<div class="chips">${online.map((p) => html`
      <button class=${'chip' + ((target.phones ?? []).includes(p.id) ? ' on' : '')} onClick=${() => pick(p.id)}>${p.name}</button>`)}</div>`}`;
}

const hasTarget = (tg) => !!tg.group || (tg.phones ?? []).length > 0;

// --- flows ---

export function FlowsPage({ sub, phones, groups, me }) {
  if (sub) return html`<${FlowPage} id=${sub} phones=${phones} groups=${groups} me=${me} />`;
  const data = useData('/api/flows');
  const flows = data?.flows ?? [];
  return html`
    <div class="page scroll">
      ${data && flows.length === 0 && html`<div class="empty">${t('consoleFlowsNone')}</div>`}
      <div class="list">
        ${flows.map((f) => html`
          <a class="li" href=${'#/flows/' + enc(f.id)}><${Icon} name="flow" /><b class="ell">${f.name}</b><span class="sp"></span>
            <span class="c3 f12">${t('consoleFlowSteps', { count: f.steps })}</span></a>`)}
      </div>
    </div>`;
}

const KIND = { action: 'consoleStepAction', batch: 'consoleStepBatch', agent: 'consoleStepAgent', handoff: 'consoleStepHandoff' };

function FlowPage({ id, phones, groups, me }) {
  const f = useData(`/api/flows/${enc(id)}`);
  const ds = useData('/api/datasets');
  const [target, setTarget] = useState({ phones: [] });
  const [dataset, setDataset] = useState('');
  const [vars, setVars] = useState({});
  const [busy, setBusy] = useState(false);
  if (!f) return html`<div class="page"></div>`;
  const columns = (ds?.datasets ?? []).find((d) => d.id === dataset)?.columns ?? [];
  const open = f.vars.filter((v) => !columns.includes(v));
  const run = async (trial) => {
    setBusy(true);
    try {
      const body = { target, dataset, trial, vars: Object.fromEntries(open.map((k) => [k, { value: vars[k] ?? '' }])) };
      const r = await act(`/api/flows/${enc(id)}/run`, body);
      location.hash = '#/tasks/' + enc(r.id);
    } catch {}
    setBusy(false);
  };
  return html`
    <div class="page scroll">
      <a class="back c3 f13" href="#/flows"><${Icon} name="back" />${t('consoleNavFlows')}</a>
      <h2 class="ph2">${f.name}</h2>
      <ol class="outline">
        ${f.steps.map((s) => html`<li><span class=${'kind ' + s.kind}>${t(KIND[s.kind] ?? 'consoleStepAction')}</span><span>${s.title}</span></li>`)}
      </ol>
      <section class="form">
        <h3>${t('consoleFlowRun')}</h3>
        <div class="fl">${t('consoleSendTo')}</div>
        <${Targets} phones=${phones} groups=${groups} target=${target} setTarget=${setTarget} />
        <div class="fl">${t('consoleSendDataset')}</div>
        <select class="field" value=${dataset} onChange=${(e) => setDataset(e.currentTarget.value)}>
          <option value="">${t('consoleFlowNoDataset')}</option>
          ${(ds?.datasets ?? []).map((d) => html`<option value=${d.id}>${d.name} · ${t('consoleRows', { count: d.rows })}</option>`)}
        </select>
        ${open.length > 0 && html`
          <div class="fl">${t('consoleFlowVars')}</div>
          ${open.map((v) => html`<label class="row f13"><span class="vname">${v}</span>
            <input class="field" value=${vars[v] ?? ''} onInput=${(e) => setVars({ ...vars, [v]: e.currentTarget.value })} /></label>`)}`}
        <div class="row">
          <span class="sp"></span>
          <button class="btn" disabled=${busy || !hasTarget(target) || !!me.busy} onClick=${() => run(true)}>${t('consoleJobStartTrial')}</button>
          <button class=${'btn pri' + (busy ? ' busy' : '')} disabled=${busy || !hasTarget(target) || !!me.busy} onClick=${() => run(false)}>${t('consoleJobStart')}</button>
        </div>
      </section>
    </div>`;
}

// --- schedules ---

export function SchedulesPage({ phones, groups, me }) {
  const data = useData('/api/schedules', ['schedules', 'jobs']);
  const [edit, setEdit] = useState('');
  const list = data?.schedules ?? [];
  const off = !!me.busy;
  const name = (id) => phones.find((p) => p.id === id)?.name ?? id;
  const targetLine = (s) => (s.device ? name(s.device)
    : s.target.group ? groups.find((g) => g.id === s.target.group)?.name ?? s.target.group
    : (s.target.phones ?? []).map(name).join(', '));
  return html`
    <div class="page scroll">
      ${data && list.length === 0 && html`<div class="empty">${t('consoleSchedulesNone')}</div>`}
      <div class="list">
        ${list.map((s) => html`
          <div class=${'li col' + (s.paused ? ' paused' : '')}>
            <div class="row">
              <${Icon} name=${s.flow ? 'flow' : 'clock'} /><b class="ell">${s.name || t('consoleSchedule')}</b><span class="sp"></span>
              <span class="c3 f12">${s.paused ? t('consoleSchedulePaused') : s.next ? t('consoleScheduleNext', { time: when(s.next) }) : ''}</span>
            </div>
            <div class="row c3 f12">
              <span class="ell">${t('consoleSendTo')}: ${targetLine(s) || '—'}</span>
              ${s.last && html`<span>· ${t('consoleScheduleLast', { time: when(s.last.started || s.last.due), end: s.last.end || '' })}</span>`}
              <span class="sp"></span>
              ${!s.device && html`<button class="btn sm" disabled=${off} onClick=${() => setEdit(edit === s.id ? '' : s.id)}>${t('consoleScheduleEditTarget')}</button>`}
              <button class="btn sm" disabled=${off} onClick=${() => act(`/api/schedules/${enc(s.id)}/pause`, { paused: !s.paused }).catch(() => {})}>
                ${t(s.paused ? 'consoleJobResume' : 'consoleJobPause')}</button>
              <button class="btn sm pri" disabled=${off} onClick=${() => act(`/api/schedules/${enc(s.id)}/run`).catch(() => {})}>${t('consoleScheduleRunNow')}</button>
            </div>
            ${edit === s.id && html`<${EditTarget} s=${s} phones=${phones} groups=${groups} done=${() => setEdit('')} />`}
          </div>`)}
      </div>
    </div>`;
}

function EditTarget({ s, phones, groups, done }) {
  const [target, setTarget] = useState(s.target.group ? { group: s.target.group } : { phones: s.target.phones ?? [] });
  const save = async () => {
    try {
      await act(`/api/schedules/${enc(s.id)}`, { target }, 'PUT');
      done();
    } catch {}
  };
  return html`
    <div class="editbox">
      <${Targets} phones=${phones} groups=${groups} target=${target} setTarget=${setTarget} />
      <div class="row"><span class="sp"></span><button class="btn sm" onClick=${done}>${t('consoleCancel')}</button>
        <button class="btn sm pri" disabled=${!hasTarget(target)} onClick=${save}>${t('consoleSave')}</button></div>
    </div>`;
}

// --- datasets ---

export function DatasetsPage({ sub }) {
  if (sub) return html`<${DatasetPage} id=${sub} />`;
  const data = useData('/api/datasets');
  const list = data?.datasets ?? [];
  return html`
    <div class="page scroll">
      ${data && list.length === 0 && html`<div class="empty">${t('consoleDatasetsNone')}</div>`}
      <div class="list">
        ${list.map((d) => html`
          <a class="li" href=${'#/datasets/' + enc(d.id)}><${Icon} name="db" /><b class="ell">${d.name}</b><span class="sp"></span>
            <span class="c3 f12">${t('consoleRows', { count: d.rows })} · ${when(d.updated)}</span></a>`)}
      </div>
    </div>`;
}

function DatasetPage({ id }) {
  const [offset, setOffset] = useState(0);
  const d = useData(`/api/datasets/${enc(id)}?offset=${offset}`);
  if (!d) return html`<div class="page"></div>`;
  return html`
    <div class="page scroll">
      <a class="back c3 f13" href="#/datasets"><${Icon} name="back" />${t('consoleNavDatasets')}</a>
      <div class="row"><h2 class="ph2 ell">${d.name}</h2><span class="sp"></span>
        <a class="btn" href=${`/api/datasets/${enc(id)}/csv`} download>${t('consoleExportCSV')}</a></div>
      <div class="tblwrap scroll">
        <table class="tbl">
          <thead><tr><th>#</th>${d.columns.map((c) => html`<th>${c}</th>`)}</tr></thead>
          <tbody>${d.cells.map((row, i) => html`<tr><td class="num c3">${d.offset + i + 1}</td>${row.map((c) => html`<td>${c}</td>`)}</tr>`)}</tbody>
        </table>
      </div>
      ${d.rows > 500 && html`<div class="row c3 f13">
        <button class="btn sm" disabled=${offset === 0} onClick=${() => setOffset(Math.max(0, offset - 500))}>${t('consolePrev')}</button>
        <span>${d.offset + 1}–${d.offset + d.cells.length} / ${d.rows}</span>
        <button class="btn sm" disabled=${d.offset + d.cells.length >= d.rows} onClick=${() => setOffset(offset + 500)}>${t('consoleNext')}</button></div>`}
    </div>`;
}

// --- activity ---

export function ActivityPage({ sub }) {
  if (sub) return html`<${ActivityTask} id=${sub} />`;
  const [q, setQ] = useState('');
  const [query, setQuery] = useState('');
  const [more, setMore] = useState([]);
  const [end, setEnd] = useState(false);
  const data = useData(`/api/activity?q=${enc(query)}`, ['tasks']);
  useEffect(() => { setMore([]); setEnd((data?.tasks?.length ?? 0) < PAGE); }, [data]);
  const tasks = [...(data?.tasks ?? []), ...more];
  const loadMore = async () => {
    const last = tasks[tasks.length - 1];
    const r = await get(`/api/activity?q=${enc(query)}&before=${enc(last.started)}`).catch(() => null);
    if (!r) return;
    setMore([...more, ...r.tasks]);
    if (r.tasks.length < PAGE) setEnd(true);
  };
  return html`
    <div class="page scroll">
      <form class="row" onSubmit=${(e) => { e.preventDefault(); setMore([]); setQuery(q); }}>
        <input class="field" type="search" placeholder=${t('consoleActivitySearch')} value=${q} onInput=${(e) => setQ(e.currentTarget.value)} />
        <a class="btn" href=${`/api/activity/csv?q=${enc(query)}`} download>${t('consoleExportCSV')}</a>
      </form>
      ${data && tasks.length === 0 && html`<div class="empty">${t('consoleActivityNone')}</div>`}
      <div class="list">
        ${tasks.map((x) => html`
          <a class="li" href=${'#/activity/' + enc(x.id)}>
            <span class="c3 f12 num when">${when(x.started)}</span><b class="ell">${x.title || x.agent}</b>
            <span class="c3 f12 ell">${x.phone} · ${x.agent}</span><span class="sp"></span>
            <span class=${'chip-s ' + (x.outcome || x.state)}>${x.outcome || x.state}</span>
          </a>`)}
      </div>
      ${!end && tasks.length > 0 && html`<button class="btn" onClick=${loadMore}>${t('consoleLoadMore')}</button>`}
    </div>`;
}

function ActivityTask({ id }) {
  const x = useData(`/api/activity/${enc(id)}`);
  if (!x) return html`<div class="page"></div>`;
  return html`
    <div class="page scroll">
      <a class="back c3 f13" href="#/activity"><${Icon} name="back" />${t('consoleNavActivity')}</a>
      <h2 class="ph2">${x.title || x.agent}</h2>
      <div class="c3 f13">${x.phone} · ${x.agent} · ${when(x.started)}</div>
      <div class="steps">${(x.steps ?? []).map((s) => html`<div class="step"><time>${new Date(s.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time><span>${s.text}</span></div>`)}</div>
    </div>`;
}
