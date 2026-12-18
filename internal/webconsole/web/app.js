import { render } from './vendor/preact.mjs';
import { useEffect, useState } from './vendor/hooks.mjs';
import { html, t, get, loadStrings, connect } from './lib.js';
import { Icon } from './icons.js';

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

function route() {
  const id = location.hash.replace(/^#\/?/, '');
  return PAGES.some((p) => p.id === id) ? id : 'phones';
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

function Console({ me }) {
  const [page, setPage] = useState(route);
  const [needs, setNeeds] = useState(false);
  const [menu, setMenu] = useState(false);
  const [online, setOnline] = useState(true);
  const [mini, setMini] = useState(null);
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
  useEffect(() => {
    if (!needs) return;
    const f = (e) => e.key === 'Escape' && setNeeds(false);
    window.addEventListener('keydown', f);
    return () => window.removeEventListener('keydown', f);
  }, [needs]);

  const shown = (p) => !p.runner || me.runner;
  const cur = PAGES.find((p) => p.id === page && shown(p)) ?? MAIN[0];
  const go = (id) => { location.hash = '#/' + id; setNeeds(false); setMenu(false); };
  const item = (p) => html`
    <a class=${'si' + (cur.id === p.id && !needs ? ' on' : '')} href=${'#/' + p.id} title=${isMini ? t(p.label) : null}
      onClick=${() => setNeeds(false)}>
      <${Icon} name=${p.icon} /><span class="lbl">${t(p.label)}</span>
    </a>`;
  const automation = AUTOMATION.filter(shown);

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
          ${item(MAIN[0])}
          <button class=${'si' + (needs ? ' on' : '')} title=${isMini ? t('consoleNavNeeds') : null}
            onClick=${() => setNeeds(!needs)}>
            <${Icon} name="bell" /><span class="lbl">${t('consoleNavNeeds')}</span>
          </button>
          ${MAIN.slice(1).filter(shown).map(item)}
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
          <div class="title">${t(cur.label)}</div>
          <span class="sp"></span>
          ${narrow && automation.length > 0 && html`
            <button class="ibtn" title=${t('consoleNavMore')} aria-label=${t('consoleNavMore')} aria-expanded=${menu}
              onClick=${() => setMenu(!menu)}><${Icon} name="more" /></button>`}
        </header>
        ${narrow && !online && html`<div class="offline">${t('consoleReconnecting')}</div>`}
        <main class="main scroll"></main>
        ${narrow && html`
          <nav class="btabs">
            ${MAIN.slice(0, 1).map((p) => tab(p, cur.id === p.id && !needs, () => go(p.id)))}
            ${tab({ icon: 'bell', label: 'consoleNavNeeds' }, needs, () => setNeeds(true))}
            ${MAIN.slice(1).filter(shown).map((p) => tab(p, cur.id === p.id && !needs, () => go(p.id)))}
          </nav>`}
      </div>
      ${menu && html`
        <div class="veil" onClick=${() => setMenu(false)}></div>
        <div class="pop menu" role="menu">
          ${automation.map((p) => html`
            <button class="mi" role="menuitem" onClick=${() => go(p.id)}><${Icon} name=${p.icon} />${t(p.label)}</button>`)}
        </div>`}
      ${needs && html`
        ${!narrow && html`<div class="scrim" onClick=${() => setNeeds(false)}></div>`}
        <section class="npanel" aria-label=${t('consoleNavNeeds')}>
          <div class="nlist">
            <div class="nlh">
              <span>${t('consoleNavNeeds')}</span><span class="sp"></span>
              ${!narrow && html`<button class="ibtn" aria-label=${t('consoleClose')} onClick=${() => setNeeds(false)}><${Icon} name="x" /></button>`}
            </div>
          </div>
          <div class="ndetail"></div>
        </section>`}
    </div>`;
}

function tab(p, on, click) {
  return html`<button class=${on ? 'on' : ''} onClick=${click}><${Icon} name=${p.icon} /><span>${t(p.label)}</span></button>`;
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
