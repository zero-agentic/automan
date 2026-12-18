import { render } from './vendor/preact.mjs';
import { useEffect, useRef, useState } from './vendor/hooks.mjs';
import { html, t, get, on, act, loadStrings, connect, useData, useToast } from './lib.js';
import { Icon } from './icons.js';
import { Wall, groupColor } from './phones.js';
import { NeedsPanel } from './needs.js';
import { TasksPage, SendTask } from './tasks.js';
import { ChatPage } from './chat.js';
import { FlowsPage, SchedulesPage, DatasetsPage, ActivityPage } from './automation.js';

// The pages: main ones in the sidebar's first part and the bottom tabs,
// automation below. runner: only where Automan runs tasks.
const MAIN = [
  { id: 'phones', icon: 'phone', label: 'consoleNavPhones' },
  { id: 'tasks', icon: 'play', label: 'consoleNavTasks', runner: true },
  { id: 'chat', icon: 'chat', label: 'consoleNavChat', runner: true },
];
const AUTOMATION = [
  { id: 'flows', icon: 'flow', label: 'consoleNavFlows', runner: true },
  { id: 'schedules', icon: 'clock', label: 'consoleNavSchedules', runner: true },
  { id: 'datasets', icon: 'db', label: 'consoleNavDatasets', runner: true },
  { id: 'activity', icon: 'pulse', label: 'consoleNavActivity', runner: true },
];
const PAGES = [...MAIN, ...AUTOMATION];

const NARROW = 720;
const COMPACT = 1100;

// route is the page the hash names, and what in it: '#/tasks/<id>'.
function route() {
  const [id, ...rest] = location.hash.replace(/^#\/?/, '').split('/');
  return PAGES.some((p) => p.id === id) ? { id, sub: decodeURIComponent(rest.join('/')) } : { id: 'phones', sub: '' };
}

function useWidth() {
  const [w, setW] = useState(window.innerWidth);
  useEffect(() => {
    const f = () => setW(window.innerWidth);
    window.addEventListener('resize', f);
    return () => window.removeEventListener('resize', f);
  }, []);
  return w;
}

// BUSY_EVERY is how often a page on a phone an agent uses asks again
// whether it still is: the agent's lease ends a while after its task.
const BUSY_EVERY = 10000;

// useMe is who the page is, read again as the phones and tasks change.
function useMe(first) {
  const [me, setMe] = useState(first);
  const busy = useRef(first.busy);
  useEffect(() => {
    let live = true;
    const load = () => get('/api/me').then((m) => { if (live) { busy.current = m.busy; setMe(m); } }).catch(() => {});
    const offs = ['phones', 'tasks'].map((k) => on(k, load));
    const i = setInterval(() => busy.current && load(), BUSY_EVERY);
    return () => { live = false; offs.forEach((f) => f()); clearInterval(i); };
  }, []);
  return me;
}

function Console({ me: first }) {
  const me = useMe(first);
  const [page, setPage] = useState(route);
  const [needs, setNeeds] = useState(false);
  const [menu, setMenu] = useState(false);
  const [online, setOnline] = useState(true);
  const [mini, setMini] = useState(null);
  const [group, setGroup] = useState('');
  const [drawer, setDrawer] = useState('');
  const phones = useData('/api/phones', ['phones', 'tasks', 'needs', 'jobs']);
  const needData = useData('/api/needs', ['needs', 'jobs', 'phones']);
  const jobData = useData(me.runner ? '/api/jobs' : null, ['jobs']);
  const [send, setSend] = useState(null);
  const msg = useToast();
  const w = useWidth();
  const narrow = w < NARROW;
  const compact = w < COMPACT;
  const isMini = !narrow && (mini ?? compact);

  useEffect(() => connect(setOnline), []);
  useEffect(() => {
    const f = () => { setPage(route()); setNeeds(false); setMenu(false); };
    window.addEventListener('hashchange', f);
    return () => window.removeEventListener('hashchange', f);
  }, []);
  useEffect(() => setMini(null), [compact]);

  const shown = (p) => !p.runner || me.runner;
  const cur = PAGES.find((p) => p.id === page.id && shown(p)) ?? MAIN[0];
  const go = (id) => { location.hash = '#/' + id; setNeeds(false); setMenu(false); };
  const item = (p) => html`
    <a class=${'si' + (cur.id === p.id && !needs ? ' on' : '')} href=${'#/' + p.id} title=${isMini ? t(p.label) : null}
      onClick=${() => setNeeds(false)}>
      <${Icon} name=${p.icon} /><span class="lbl">${t(p.label)}</span>
      ${p.id === 'tasks' && runningCount > 0 && html`<span class="cnt">${runningCount}</span>`}
    </a>`;
  const automation = AUTOMATION.filter(shown);
  const list = phones?.phones ?? [];
  const groups = phones?.groups ?? [];
  const needCount = needData?.items?.length ?? 0;
  const runningCount = (jobData?.jobs ?? []).filter((j) => j.state === 'running').length;
  const stopAll = () => {
    if (confirm(t('consoleStopAllAsk'))) act('/api/stop-all').catch(() => {});
  };
  const pickGroup = (id) => { setGroup(id); go('phones'); };
  const openPhone = (id) => { setNeeds(false); setGroup(''); go('phones'); setDrawer(id); };

  return html`
    <div class=${'app' + (narrow ? ' narrow' : '') + (isMini ? ' mini' : '')}>
      <aside class="side">
        <div class="sh">
          <div class="brand"><i></i><b>Automan</b></div>
          <span class="sp"></span>
          <button class="ibtn" title=${t('consoleSidebarCollapse')} aria-label=${t('consoleSidebarCollapse')}
            onClick=${() => setMini(true)}><${Icon} name="side" /></button>
        </div>
        <nav class="sn">
          <a class=${'si' + (cur.id === 'phones' && !needs && !group ? ' on' : '')} href="#/phones" title=${isMini ? t('consoleNavPhones') : null}
            onClick=${() => { setNeeds(false); setGroup(''); }}>
            <${Icon} name="phone" /><span class="lbl">${t('consoleNavPhones')}</span>
            ${list.length > 0 && html`<span class="cnt">${list.length}</span>`}
          </a>
          <button class=${'si' + (needs ? ' on' : '')} title=${isMini ? t('consoleNavNeeds') : null}
            onClick=${() => setNeeds(!needs)}>
            <${Icon} name="bell" /><span class="lbl">${t('consoleNavNeeds')}</span>
            ${needCount > 0 && html`<span class="cnt amb">${needCount}</span>`}
          </button>
          ${MAIN.slice(1).filter(shown).map(item)}
          ${groups.length > 0 && html`
            <div class="ssec">${t('consoleNavGroups')}</div>
            ${groups.map((g, i) => {
              const members = list.filter((p) => g.members.includes(p.id));
              return html`
                <button class=${'si' + (cur.id === 'phones' && !needs && group === g.id ? ' on' : '')} title=${isMini ? g.name : null}
                  onClick=${() => pickGroup(g.id)}>
                  <i class="gsw" style=${`background:${groupColor(i)}`}></i><span class="lbl ell">${g.name}</span>
                  ${members.some((p) => p.need) && html`<span class="adot"></span>`}
                  <span class="cnt">${members.length}</span>
                </button>`;
            })}`}
          ${automation.length > 0 && html`
            <div class="ssec">${t('consoleNavAutomation')}</div>
            ${automation.map(item)}`}
        </nav>
        <div class="sf">
          ${isMini
            ? html`<button class="ibtn" title=${t('consoleSidebarExpand')} aria-label=${t('consoleSidebarExpand')}
                onClick=${() => setMini(false)}><${Icon} name="side" /></button>`
            : html`<span class=${'dot' + (online ? ' on' : '')}></span>
                <span class="lbl ell">${me.computer} · ${online ? t('consoleConnected') : t('consoleReconnecting')}</span>`}
        </div>
      </aside>
      <div class="shell">
        <header class="bar">
          <div class="title">${cur.id === 'phones' && group ? groups.find((g) => g.id === group)?.name ?? t(cur.label) : t(cur.label)}</div>
          <span class="sp"></span>
          ${me.runner && (cur.id === 'phones' || cur.id === 'tasks') && html`
            <button class=${narrow ? 'ibtn' : 'btn pri'} title=${t('consoleSendTask')} aria-label=${t('consoleSendTask')}
              disabled=${!!me.busy} onClick=${() => setSend({ group })}>
              <${Icon} name="plus" />${!narrow && t('consoleSendTask')}
            </button>`}
          ${cur.id === 'phones' && list.some((p) => p.task) && html`
            <button class=${narrow ? 'ibtn stop' : 'btn red'} title=${t('consoleStopAll')} aria-label=${t('consoleStopAll')}
              disabled=${!!me.busy} onClick=${stopAll}>
              <${Icon} name="stop" />${!narrow && t('consoleStopAll')}
            </button>`}
          ${narrow && automation.length > 0 && html`
            <button class="ibtn" title=${t('consoleNavMore')} aria-label=${t('consoleNavMore')} aria-expanded=${menu}
              onClick=${() => setMenu(!menu)}><${Icon} name="more" /></button>`}
        </header>
        ${narrow && !online && html`<div class="banner">${t('consoleReconnecting')}</div>`}
        ${me.busy && html`<div class="banner">${t('consoleBusyBanner', { phone: me.busy })}</div>`}
        <main class="main">
          ${cur.id === 'phones' && html`
            ${narrow && groups.length > 0 && html`
              <div class="gtabs">
                <button class=${group ? '' : 'on'} onClick=${() => setGroup('')}>${t('consoleAllPhones')}</button>
                ${groups.map((g) => html`<button class=${group === g.id ? 'on' : ''} onClick=${() => setGroup(g.id)}>${g.name}</button>`)}
              </div>`}
            <${Wall} data=${phones} me=${me} group=${group} narrow=${narrow} open=${drawer} setOpen=${setDrawer}
              openNeeds=${() => setNeeds(true)} onSend=${me.runner ? (ids) => setSend({ phones: ids }) : null} />`}
          ${cur.id === 'tasks' && html`<${TasksPage} key=${page.sub} sub=${page.sub} me=${me} onSend=${setSend} />`}
          ${cur.id === 'flows' && html`<${FlowsPage} key=${page.sub} sub=${page.sub} phones=${list} groups=${groups} me=${me} />`}
          ${cur.id === 'schedules' && html`<${SchedulesPage} phones=${list} groups=${groups} me=${me} />`}
          ${cur.id === 'datasets' && html`<${DatasetsPage} key=${page.sub} sub=${page.sub} />`}
          ${cur.id === 'activity' && html`<${ActivityPage} key=${page.sub} sub=${page.sub} />`}
          ${cur.id === 'chat' && html`<${ChatPage} sub=${page.sub} narrow=${narrow} phones=${list} me=${me} onSend=${setSend}
            openPhone=${openPhone} />`}
        </main>
        ${narrow && html`
          <nav class="btabs">
            ${MAIN.slice(0, 1).map((p) => tab(p, cur.id === p.id && !needs, () => go(p.id)))}
            ${tab({ icon: 'bell', label: 'consoleNavNeeds' }, needs, () => setNeeds(true), needCount)}
            ${MAIN.slice(1).filter(shown).map((p) => tab(p, cur.id === p.id && !needs, () => go(p.id)))}
          </nav>`}
      </div>
      ${menu && html`
        <div class="veil" onClick=${() => setMenu(false)}></div>
        <div class="pop menu" role="menu">
          ${automation.map((p) => html`
            <button class="mi" role="menuitem" onClick=${() => go(p.id)}><${Icon} name=${p.icon} />${t(p.label)}</button>`)}
        </div>`}
      ${send && html`<${SendTask} init=${send} phones=${list} groups=${groups} onClose=${() => setSend(null)}
        onStarted=${(id) => { setSend(null); location.hash = '#/tasks/' + encodeURIComponent(id); }} />`}
      ${msg && html`<div class="toast" role="status">${msg}</div>`}
      ${needs && html`<${NeedsPanel} data=${needData} narrow=${narrow} me=${me} onClose=${() => setNeeds(false)}
        openPhone=${openPhone} />`}
    </div>`;
}

function tab(p, on, click, count = 0) {
  return html`<button class=${on ? 'on' : ''} onClick=${click}><${Icon} name=${p.icon} /><span>${t(p.label)}</span>${count > 0 && html`<em>${count}</em>`}</button>`;
}

function Refused({ me }) {
  const key = {
    self: 'consoleRefusedSelf',
    other_user: 'consoleRefusedOtherUser',
    tagged: 'consoleRefusedTagged',
    unknown: 'consoleRefusedUnknown',
    no_owner: 'consoleRefusedNoOwner',
  }[me.refused] ?? 'consoleRefusedUnknown';
  return html`
    <div class="notice">
      <div class="card">
        <div class="brand"><i></i><b>Automan</b></div>
        <h1>${t('consoleRefusedTitle')}</h1>
        <p>${t(key, { login: me.login ?? '' })}</p>
      </div>
    </div>`;
}

function Unreachable() {
  return html`
    <div class="notice">
      <div class="card">
        <div class="brand"><i></i><b>Automan</b></div>
        <h1>${t('consoleUnreachable')}</h1>
        <button class="btn" onClick=${() => location.reload()}><${Icon} name="reload" />${t('consoleReload')}</button>
      </div>
    </div>`;
}

async function main() {
  const root = document.getElementById('root');
  try {
    await loadStrings();
    const me = await get('/api/me');
    render(me.refused ? html`<${Refused} me=${me} />` : html`<${Console} me=${me} />`, root);
  } catch {
    render(html`<${Unreachable} />`, root);
  }
}

main();
