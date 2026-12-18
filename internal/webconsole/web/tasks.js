import { useEffect, useState } from './vendor/hooks.mjs';
import { html, t, act, useData } from './lib.js';
import { Icon } from './icons.js';

const LIVE = ['running', 'paused', 'interrupted'];

// stateKey is the words of a task's state.
const stateKey = (j) => (j.needsGrant ? 'consoleJobNeedsGrant' : {
  proposed: 'consoleJobProposed', running: 'consoleJobRunning', paused: 'consoleJobPaused', interrupted: 'consoleJobInterrupted',
  done: 'consoleJobDone', failed: 'consoleJobFailed', stopped: 'consoleJobStopped',
}[j.state] ?? 'consoleJobRunning');

// Progress is a task's rows as a bar: done, failed, asking, running, the rest.
function Progress({ j }) {
  const total = Math.max(1, j.rows);
  const seg = (n, cls) => n > 0 && html`<i class=${cls} style=${`width:${(n / total) * 100}%`}></i>`;
  return html`<div class="prog">${seg(j.done, 'ok')}${seg(j.failed, 'bad')}${seg(j.asks, 'ask')}${seg(j.running, 'run')}</div>`;
}

function JobCard({ j }) {
  return html`
    <a class="jcard" href=${'#/tasks/' + encodeURIComponent(j.id)}>
      <div class="row"><b class="ell">${j.title}</b><span class="sp"></span><span class=${'chip-s ' + j.state}>${t(stateKey(j))}</span></div>
      ${j.state !== 'proposed' && html`<${Progress} j=${j} />`}
      <div class="row c3 f12 num">
        ${j.state !== 'proposed' && html`<span>${t('consoleJobRowsDone', { done: j.done, rows: j.rows })}</span>`}
        ${j.failed > 0 && html`<span class="bad">${t('consoleJobRowsFailed', { count: j.failed })}</span>`}
        ${j.asks > 0 && html`<span class="ask">${t('consoleJobRowsAsk', { count: j.asks })}</span>`}
        <span class="sp"></span><span>${t('consolePhoneCount', { count: j.phones })}</span>
      </div>
    </a>`;
}

// TasksPage lists the tasks, or shows one.
export function TasksPage({ sub, me, onSend }) {
  if (sub) return html`<${JobPage} id=${sub} me=${me} onSend=${onSend} />`;
  const data = useData('/api/jobs', ['jobs']);
  const jobs = data?.jobs ?? [];
  const parts = [
    ['consoleJobsProposed', jobs.filter((j) => j.state === 'proposed')],
    ['consoleJobsLive', jobs.filter((j) => LIVE.includes(j.state))],
    ['consoleJobsEnded', jobs.filter((j) => j.state !== 'proposed' && !LIVE.includes(j.state))],
  ];
  return html`
    <div class="page scroll">
      ${data && jobs.length === 0 && html`<div class="empty">${t('consoleJobsNone')}</div>`}
      ${parts.map(([key, list]) => list.length > 0 && html`
        <section class="psec">
          <h3>${t(key)} <span class="c3 num">${list.length}</span></h3>
          <div class="jgrid">${list.map((j) => html`<${JobCard} key=${j.id} j=${j} />`)}</div>
        </section>`)}
    </div>`;
}

const jobPost = (id, what, body) => act(`/api/jobs/${encodeURIComponent(id)}/${what}`, body);

// useBusy runs an action once at a time, and says while it runs.
function useBusy() {
  const [busy, setBusy] = useState('');
  const run = (name, fn) => async () => {
    if (busy) return;
    setBusy(name);
    try { await fn(); } catch {}
    setBusy('');
  };
  return [busy, run];
}

function JobPage({ id, me, onSend }) {
  const j = useData(`/api/jobs/${encodeURIComponent(id)}`, ['jobs']);
  const [busy, run] = useBusy();
  const [sel, setSel] = useState([]);
  const [once, setOnce] = useState('');
  useEffect(() => { if (j) setOnce(String(j.concurrency || '')); }, [j?.concurrency]);
  if (!j) return html`<div class="page"></div>`;
  const off = !!me.busy;
  const b = (name, label, fn, cls = '') => html`
    <button class=${'btn ' + cls + (busy === name ? ' busy' : '')} disabled=${off || (busy && busy !== name)} onClick=${run(name, fn)}>${t(label)}</button>`;
  const failed = j.list.filter((r) => ['failed', 'stopped', 'skipped', 'interrupted'].includes(r.state)).map((r) => r.row);
  const retry = sel.length > 0 ? sel : failed;
  const live = LIVE.includes(j.state);
  const ended = !live && j.state !== 'proposed';
  const toggle = (row) => setSel(sel.includes(row) ? sel.filter((x) => x !== row) : [...sel, row]);
  return html`
    <div class="page scroll">
      <a class="back c3 f13" href="#/tasks"><${Icon} name="back" />${t('consoleNavTasks')}</a>
      <div class="jhead">
        <div class="col">
          <h2>${j.title}</h2>
          <div class="row c3 f13"><span class=${'chip-s ' + j.state}>${t(stateKey(j))}</span>
            ${j.state !== 'proposed' && html`<span>${t('consoleJobRowsDone', { done: j.done, rows: j.rows })}</span>`}
            ${j.trial && !j.continued && html`<span>${t('consoleJobTrial')}</span>`}</div>
        </div>
        <span class="sp"></span>
        <div class="row wrap">
          ${j.state === 'proposed' && html`
            ${b('discard', 'consoleJobDiscard', () => jobPost(id, 'discard'))}
            ${j.compose && html`<button class="btn" disabled=${off} onClick=${() => onSend({ edit: j })}>${t('consoleJobEdit')}</button>`}
            ${b('confirm', j.trial ? 'consoleJobStartTrial' : 'consoleJobStart', () => jobPost(id, 'confirm'), 'pri')}`}
          ${j.state === 'running' && j.trial && !j.continued && j.done > 0 && b('continue', 'consoleJobContinue', () => jobPost(id, 'continue'), 'pri')}
          ${j.state === 'running' && b('pause', 'consoleJobPause', () => jobPost(id, 'pause'))}
          ${(j.state === 'paused' || j.state === 'interrupted' || (live && j.needsGrant)) && b('resume', 'consoleJobResume', () => jobPost(id, 'resume'), 'pri')}
          ${live && b('stop', 'consoleStop', () => jobPost(id, 'stop'), 'red')}
          ${ended && retry.length > 0 && b('retry', sel.length ? 'consoleJobRetryPicked' : 'consoleJobRetryFailed', () => jobPost(id, 'retry', { rows: retry }).then(() => setSel([])))}
          ${ended && j.dataset && j.outputs.length > 0 && b('writeback', 'consoleJobWriteBack', () => jobPost(id, 'writeback', { fields: j.outputs.map((o) => o.name), replace: false }))}
          ${j.undo && b('undo', 'consoleJobUndoWriteBack', () => jobPost(id, 'undo-writeback'))}
          <a class="btn" href=${`/api/jobs/${encodeURIComponent(id)}/csv`} download>${t('consoleExportCSV')}</a>
        </div>
      </div>
      ${j.state !== 'proposed' && html`<${Progress} j=${j} />`}
      ${j.text && html`<div class="jtext">${j.text}</div>`}
      <div class="jmeta">
        ${live && html`
          <label class="row f13">${t('consoleJobOnce')}
            <input class="field num sm" type="number" min="1" max=${j.members.length} value=${once}
              onInput=${(e) => setOnce(e.currentTarget.value)} />
            <button class="btn sm" disabled=${off || !once || Number(once) === j.concurrency}
              onClick=${run('once', () => jobPost(id, 'concurrency', { n: Number(once) }))}>${t('consoleApply')}</button>
          </label>`}
        <div class="chips">
          ${j.members.map((p) => html`
            <span class=${'tag' + (p.out ? ' out' : '')} title=${p.quarantined || ''}>${p.name || p.id}
              ${live && !p.out && j.members.length > 1 && html`<button class="tx" aria-label=${t('consoleJobRemovePhone')}
                disabled=${off} onClick=${run('rm' + p.id, () => jobPost(id, 'phones', { remove: [p.id] }))}><${Icon} name="x" /></button>`}
            </span>`)}
        </div>
      </div>
      <div class="tblwrap scroll">
        <table class="tbl">
          <thead><tr>
            ${ended && html`<th></th>`}<th>#</th><th>${t('consoleJobColState')}</th><th>${t('consoleJobColPhone')}</th>
            ${j.outputs.map((o) => html`<th>${o.name}</th>`)}<th>${t('consoleJobColResult')}</th>
          </tr></thead>
          <tbody>
            ${j.list.map((r) => html`
              <tr>
                ${ended && html`<td><input type="checkbox" checked=${sel.includes(r.row)} onChange=${() => toggle(r.row)} aria-label=${String(r.row)} /></td>`}
                <td class="num">${r.row}${r.name && html` <span class="c3">${r.name}</span>`}</td>
                <td><span class=${'chip-s ' + (r.state || 'queued')}>${t(subKey(r.state))}</span></td>
                <td>${r.deviceName}</td>
                ${j.outputs.map((o) => html`<td class=${r.unsure?.includes(o.name) ? 'unsure' : ''}>${r.values?.[o.name] ?? ''}</td>`)}
                <td class="ell wide">${r.cause || r.summary}</td>
              </tr>`)}
          </tbody>
        </table>
      </div>
    </div>`;
}

const subKey = (s) => ({
  running: 'consoleRowRunning', waiting: 'consoleRowWaiting', held: 'consoleRowHeld', review: 'consoleRowReview',
  done: 'consoleRowDone', unattended: 'consoleRowDone', failed: 'consoleRowFailed', skipped: 'consoleRowSkipped',
  stopped: 'consoleRowStopped', interrupted: 'consoleRowInterrupted',
}[s] ?? 'consoleRowQueued');

// parseTable reads pasted rows: tab or comma separated, the first line the
// column names.
function parseTable(text) {
  const lines = text.split(/\r?\n/).filter((l) => l.trim() !== '');
  if (lines.length < 2) return null;
  const sep = lines[0].includes('\t') ? '\t' : ',';
  const split = (l) => l.split(sep).map((c) => c.trim());
  const columns = split(lines[0]);
  return { columns, rows: lines.slice(1).map((l) => { const r = split(l); return columns.map((_, i) => r[i] ?? ''); }) };
}

// SendTask is the form that sends a task to phones.
export function SendTask({ init, phones, groups, onClose, onStarted }) {
  const edit = init.edit;
  const base = edit?.compose ?? {};
  const [text, setText] = useState(base.text ?? '');
  const [target, setTarget] = useState(base.target?.phones ?? init.phones ?? []);
  const [group, setGroup] = useState(base.target?.group ?? init.group ?? '');
  const [dist, setDist] = useState(base.dist ?? 'each');
  const [source, setSource] = useState('dataset');
  const [dsid, setDsid] = useState(base.data?.dataset ?? '');
  const [paste, setPaste] = useState('');
  const [assign, setAssign] = useState(base.assign || 'queue');
  const [outputs, setOutputs] = useState(base.outputs ?? []);
  const [once, setOnce] = useState(base.once ?? '');
  const [retry, setRetry] = useState(base.retry ?? 0);
  const [more, setMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const ds = useData(dist === 'rows' ? '/api/datasets' : null);
  const online = phones.filter((p) => p.status !== 'offline');

  const submit = async (trial) => {
    setErr('');
    const data = dist !== 'rows' ? {} : source === 'dataset'
      ? { kind: 'dataset', dataset: dsid }
      : (() => { const tb = parseTable(paste); return tb ? { kind: 'rows', columns: tb.columns, rows: tb.rows } : null; })();
    if (data === null) { setErr(t('consoleSendNoRows')); return; }
    const body = {
      ...base, text, dist, target: group ? { group } : { phones: target }, data,
      assign: dist === 'rows' ? assign : '', outputs: outputs.filter((o) => o.name.trim()), trial,
      once, retry: Number(retry) || 0, per_row: base.per_row ?? {},
    };
    setBusy(true);
    try {
      const r = await act('/api/jobs', body);
      if (edit) await act(`/api/jobs/${encodeURIComponent(edit.id)}/discard`).catch(() => {});
      onStarted(r.id);
    } catch (e) {
      setErr(e.detail || t('consoleFailed'));
    }
    setBusy(false);
  };
  const can = text.trim() && (group || target.length > 0) && (dist !== 'rows' || (source === 'dataset' ? dsid : paste.trim()));
  const pick = (id) => setTarget(target.includes(id) ? target.filter((x) => x !== id) : [...target, id]);

  return html`
    <div class="scrim modal-scrim" onClick=${onClose}></div>
    <div class="modal" role="dialog" aria-label=${t('consoleSendTask')}>
      <div class="mh"><b>${t(edit ? 'consoleJobEdit' : 'consoleSendTask')}</b><span class="sp"></span>
        <button class="ibtn" aria-label=${t('consoleClose')} onClick=${onClose}><${Icon} name="x" /></button></div>
      <div class="mb scroll">
        <div class="fl">${t('consoleSendTo')}</div>
        <div class="chips">
          ${groups.map((g) => html`<button class=${'chip' + (group === g.id ? ' on' : '')} onClick=${() => setGroup(group === g.id ? '' : g.id)}>${g.name}</button>`)}
        </div>
        ${!group && html`<div class="chips">
          ${online.map((p) => html`<button class=${'chip' + (target.includes(p.id) ? ' on' : '')} onClick=${() => pick(p.id)}>${p.name}</button>`)}
        </div>`}
        <div class="fl">${t('consoleSendWhat')}</div>
        <textarea class="field area" rows="4" placeholder=${t('consoleSendWhatHint')} value=${text} onInput=${(e) => setText(e.currentTarget.value)}></textarea>
        <div class="fl">${t('consoleSendSplit')}</div>
        <div class="seg2">
          <button class=${dist === 'each' ? 'on' : ''} onClick=${() => setDist('each')}>${t('consoleSendEach')}</button>
          <button class=${dist === 'rows' ? 'on' : ''} onClick=${() => setDist('rows')}>${t('consoleSendByData')}</button>
        </div>
        ${dist === 'rows' && html`
          <div class="seg2 sm">
            <button class=${source === 'dataset' ? 'on' : ''} onClick=${() => setSource('dataset')}>${t('consoleSendDataset')}</button>
            <button class=${source === 'paste' ? 'on' : ''} onClick=${() => setSource('paste')}>${t('consoleSendPaste')}</button>
          </div>
          ${source === 'dataset'
            ? html`<select class="field" value=${dsid} onChange=${(e) => setDsid(e.currentTarget.value)}>
                <option value="">${t('consoleSendPickDataset')}</option>
                ${(ds?.datasets ?? []).map((d) => html`<option value=${d.id}>${d.name} · ${t('consoleRows', { count: d.rows })}</option>`)}
              </select>`
            : html`<textarea class="field area mono" rows="5" placeholder=${t('consoleSendPasteHint')} value=${paste} onInput=${(e) => setPaste(e.currentTarget.value)}></textarea>`}
          <select class="field" value=${assign} onChange=${(e) => setAssign(e.currentTarget.value)}>
            <option value="queue">${t('consoleAssignQueue')}</option>
            <option value="round_robin">${t('consoleAssignRoundRobin')}</option>
          </select>`}
        <div class="fl">${t('consoleSendOutputs')}</div>
        ${outputs.map((o, i) => html`
          <div class="row">
            <input class="field" value=${o.name} placeholder=${t('consoleOutputName')}
              onInput=${(e) => setOutputs(outputs.map((x, k) => (k === i ? { ...x, name: e.currentTarget.value } : x)))} />
            <select class="field narrowf" value=${o.type} onChange=${(e) => setOutputs(outputs.map((x, k) => (k === i ? { ...x, type: e.currentTarget.value } : x)))}>
              <option value="text">${t('consoleFieldText')}</option><option value="number">${t('consoleFieldNumber')}</option>
              <option value="bool">${t('consoleFieldBool')}</option>
            </select>
            <button class="ibtn" aria-label=${t('consoleRemove')} onClick=${() => setOutputs(outputs.filter((_, k) => k !== i))}><${Icon} name="x" /></button>
          </div>`)}
        <button class="btn sm ghost" onClick=${() => setOutputs([...outputs, { name: '', type: 'text' }])}><${Icon} name="plus" />${t('consoleAddOutput')}</button>
        <button class="more" onClick=${() => setMore(!more)}>${t('consoleMoreSettings')}</button>
        ${more && html`
          <div class="grid2">
            <label>${t('consoleJobOnce')}<input class="field" type="number" min="1" value=${once} placeholder=${t('consoleAllPhonesAtOnce')} onInput=${(e) => setOnce(e.currentTarget.value)} /></label>
            <label>${t('consoleRetry')}<input class="field" type="number" min="0" max="3" value=${retry} onInput=${(e) => setRetry(e.currentTarget.value)} /></label>
          </div>`}
        ${err && html`<div class="callout red">${err}</div>`}
      </div>
      <div class="mf">
        <span class="sp"></span>
        <button class="btn lg" disabled=${!can || busy} onClick=${() => submit(true)}>${t('consoleJobStartTrial')}</button>
        <button class=${'btn lg pri' + (busy ? ' busy' : '')} disabled=${!can || busy} onClick=${() => submit(false)}>${t('consoleJobStart')}</button>
      </div>
    </div>`;
}
