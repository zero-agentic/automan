import { useEffect, useMemo, useRef, useState } from './vendor/hooks.mjs';
import { html, t, act, useData, toast } from './lib.js';
import { Icon } from './icons.js';
import { hub } from './video.js';

// The order of the wall: what waits for the person first.
const RANK = { needs_you: 0, locked: 1, needs_setup: 2, in_control: 3, working: 4, idle: 5, connecting: 6, offline: 7 };
const rank = (p) => (p.need && p.need !== 'setup' ? 0 : RANK[p.status] ?? 5);

export function sortPhones(phones) {
  return [...phones].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
}

// The filters of the status menu.
const FILTERS = { all: 'consoleFilterAll', needs: 'consoleFilterNeeds', running: 'consoleFilterRunning', idle: 'consoleFilterIdle', offline: 'consoleFilterOffline' };

function filterOf(p) {
  switch (p.status) {
    case 'offline':
    case 'connecting':
      return 'offline';
    case 'needs_you':
    case 'needs_setup':
    case 'locked':
      return 'needs';
    case 'working':
    case 'in_control':
      return 'running';
  }
  return p.need ? 'needs' : 'idle';
}

// label is the word under a tile that says what the phone waits for, or
// how it is; '' when it works or idles.
export function label(p) {
  const key = {
    pay: 'consoleTilePay',
    approval: 'consoleTileApproval',
    handoff: 'consoleTileHandoff',
    unlock: 'consoleTileLocked',
    setup: 'consoleTileSetup',
  }[p.need] ?? {
    locked: 'consoleTileLocked',
    needs_setup: 'consoleTileSetup',
    in_control: 'consoleTileInControl',
    offline: 'consoleTileOffline',
    connecting: 'consoleTileConnecting',
  }[p.status];
  return key ? t(key) : '';
}

const quiet = (p) => p.status === 'idle' || p.status === 'offline' || p.status === 'connecting';
const tone = (p) => (p.need || p.status === 'locked' || p.status === 'needs_setup' ? 'needs_you' : p.status);

// Group colors, by the group's place.
const COLORS = ['#5450d6', '#e0663a', '#2f9e5a', '#c2417f', '#2b8fbd', '#9a6b1f', '#7a52c7', '#4b7f52'];
export const groupColor = (i) => COLORS[i % COLORS.length];

const SIZE_KEY = 'automan.tileWidth';

// Wall is the phones page.
export function Wall({ data, me, group, narrow, open, setOpen, openNeeds, onSend }) {
  const [filter, setFilter] = useState('all');
  const [tw, setTw] = useState(() => Number(localStorage.getItem(SIZE_KEY)) || 150);
  const [sel, setSel] = useState(() => new Set());
  const [big, setBig] = useState('');
  const phones = data?.phones ?? [];
  const groups = data?.groups ?? [];

  useEffect(() => localStorage.setItem(SIZE_KEY, String(tw)), [tw]);
  useEffect(() => {
    const ids = new Set(phones.map((p) => p.id));
    if ([...sel].some((id) => !ids.has(id))) setSel(new Set([...sel].filter((id) => ids.has(id))));
    if (open && !ids.has(open)) setOpen('');
    if (big && !ids.has(big)) setBig('');
  }, [data]);
  useEffect(() => {
    const f = (e) => {
      if (e.key !== 'Escape') return;
      if (big) setBig('');
      else if (open) setOpen('');
      else if (sel.size) setSel(new Set());
    };
    window.addEventListener('keydown', f);
    return () => window.removeEventListener('keydown', f);
  }, [big, open, sel]);

  const g = groups.find((x) => x.id === group);
  const shown = useMemo(
    () => sortPhones(phones.filter((p) => (!g || g.members.includes(p.id)) && (filter === 'all' || filterOf(p) === filter))),
    [phones, g, filter],
  );
  const toggle = (id) => setSel((cur) => {
    const next = new Set(cur);
    if (next.has(id)) next.delete(id);
    else if (phones.find((p) => p.id === id && p.status !== 'offline')) next.add(id);
    return next;
  });
  const byId = (id) => phones.find((p) => p.id === id);

  return html`
    <div class=${'wallpage' + (sel.size ? ' picking' : '')}>
      <div class="wallh">
        <select class="sel" aria-label=${t('consoleFilter')} value=${filter} onChange=${(e) => setFilter(e.currentTarget.value)}>
          ${Object.entries(FILTERS).map(([f, key]) => html`<option value=${f}>${t(key)}</option>`)}
        </select>
        <span class="c3 f12 num">${t('consolePhoneCount', { count: shown.length })}</span>
        <span class="sp"></span>
        ${!narrow && html`
          <label class="sizer" title=${t('consoleTileSize')}>
            <${Icon} name="phone" />
            <input type="range" min="96" max="260" step="4" value=${tw} aria-label=${t('consoleTileSize')}
              onInput=${(e) => setTw(Number(e.currentTarget.value))} />
          </label>`}
      </div>
      <div class="wall scroll">
        ${shown.length === 0
          ? html`<div class="empty">${phones.length === 0 ? t('consoleNoPhones') : t('consoleNoMatch')}</div>`
          : html`<div class="grid" style=${`--tw:${narrow ? Math.min(tw, 160) : tw}px`}>
              ${shown.map((p) => html`<${Tile} key=${p.id} p=${p} picked=${sel.has(p.id)} isOpen=${open === p.id}
                onOpen=${() => setOpen(p.id)} onBig=${() => !narrow && setBig(p.id)} onPick=${() => toggle(p.id)} />`)}
            </div>`}
      </div>
      ${sel.size > 0 && html`<${SelBar} ids=${[...sel]} phones=${phones} groups=${groups} me=${me} onSend=${onSend} onClear=${() => setSel(new Set())} />`}
      ${open && byId(open) && html`<${Drawer} key=${open} p=${byId(open)} groups=${groups} me=${me} narrow=${narrow}
        onClose=${() => setOpen('')} onBig=${() => { setBig(open); }} openNeeds=${openNeeds} />`}
      ${big && byId(big) && html`<${Big} p=${byId(big)} me=${me} onClose=${() => setBig('')} />`}
    </div>`;
}

// useVisible reports whether ref's element is on screen.
function useVisible(ref) {
  const [on, setOn] = useState(false);
  useEffect(() => {
    const o = new IntersectionObserver(([e]) => setOn(e.isIntersecting), { rootMargin: '120px' });
    o.observe(ref.current);
    return () => o.disconnect();
  }, []);
  return on;
}

// useHubState is the phone's video state.
function useHubState(id) {
  const [st, setSt] = useState(hub.state(id));
  useEffect(() => hub.follow(() => setSt(hub.state(id))), [id]);
  return st;
}

function Tile({ p, picked, isOpen, onOpen, onBig, onPick }) {
  const ref = useRef();
  const visible = useVisible(ref);
  const click = (e) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || document.querySelector('.picking')) onPick();
    else onOpen();
  };
  const lbl = label(p);
  return html`
    <div ref=${ref} class=${['t', tone(p), quiet(p) ? 'quiet' : '', picked ? 'picked' : '', isOpen ? 'open' : ''].join(' ')}
      role="button" tabindex="0" aria-label=${p.name} onClick=${click} onDblClick=${onBig}
      onKeyDown=${(e) => e.key === 'Enter' && onOpen()}>
      <div class="ph">
        <div class="scr">
          ${visible && p.status !== 'offline' && html`<${Screen} id=${p.id} />`}
          <${ScreenNote} p=${p} />
        </div>
      </div>
      ${p.queued > 0 && html`<span class="q">${t('consoleQueued', { count: p.queued })}</span>`}
      <button class="ring" aria-label=${t('consoleSelect')} onClick=${(e) => { e.stopPropagation(); onPick(); }}></button>
      <div class="nm">
        <span class=${'dot ' + p.status}></span><b class="ell">${p.name}</b>
        ${lbl && html`<em>${lbl}</em>`}
      </div>
      ${p.line !== lbl && html`<div class="ln ell">${p.line}</div>`}
    </div>`;
}

// ScreenNote says why a screen shows no live picture.
function ScreenNote({ p }) {
  const st = useHubState(p.id);
  let key = '';
  if (p.status === 'offline') key = 'consoleTileOffline';
  else if (p.status === 'connecting') key = 'consoleTileConnecting';
  else if (!hub.supported || st === 'unsupported') key = 'consoleVideoUnsupported';
  else if (st === 'error') key = 'consoleVideoFailed';
  if (key) return html`<div class="snote">${t(key)}</div>`;
  if (st === '' && p.platform === 'ios' && p.status === 'idle') return html`<div class="snote">${p.line}</div>`;
  return null;
}

// Screen shows the phone's pictures.
export function Screen({ id, focus }) {
  const ref = useRef();
  useEffect(() => hub.attach(id, ref.current), [id]);
  useEffect(() => {
    if (!focus) return;
    hub.setFocus(id);
    return () => hub.setFocus('');
  }, [id, focus]);
  return html`<canvas ref=${ref} class="video"></canvas>`;
}

// TouchScreen is the focused phone's screen, which takes the person's
// finger: x and y from 0 to 1 across the upright picture.
function TouchScreen({ p, me }) {
  const wrap = useRef();
  useEffect(() => {
    hub.onBusy = () => toast(t('consoleBusyRefused'));
    const el = wrap.current;
    let down = false, raf = 0, last = null;
    const at = (e) => {
      const c = el.querySelector('canvas');
      const r = c.getBoundingClientRect();
      return {
        x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)),
        y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)),
        turn: Number(c.dataset.turn || 0),
      };
    };
    const send = (a, pt) => hub.touch(a, pt.x, pt.y, pt.turn);
    const up = () => {
      if (!down) return;
      down = false;
      cancelAnimationFrame(raf);
      if (last) send('up', last);
    };
    const onDown = (e) => {
      if (e.button !== 0 || me.busy) return;
      e.preventDefault();
      el.setPointerCapture(e.pointerId);
      down = true;
      last = at(e);
      send('down', last);
    };
    const onMove = (e) => {
      if (!down) return;
      last = at(e);
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => send('move', last));
    };
    const onMenu = (e) => {
      e.preventDefault();
      if (!me.busy) hub.key('back');
    };
    const onWheel = (e) => {
      if (down || me.busy) return;
      e.preventDefault();
      const s = at(e);
      const dy = Math.max(-0.3, Math.min(0.3, -e.deltaY / 1200));
      send('down', s);
      send('move', { ...s, y: Math.min(1, Math.max(0, s.y + dy / 2)) });
      send('up', { ...s, y: Math.min(1, Math.max(0, s.y + dy)) });
    };
    const onHide = () => up();
    el.addEventListener('pointerdown', onDown);
    el.addEventListener('pointermove', onMove);
    el.addEventListener('pointerup', up);
    el.addEventListener('pointercancel', up);
    el.addEventListener('lostpointercapture', up);
    el.addEventListener('contextmenu', onMenu);
    el.addEventListener('wheel', onWheel, { passive: false });
    window.addEventListener('blur', onHide);
    document.addEventListener('visibilitychange', onHide);
    window.addEventListener('pagehide', onHide);
    return () => {
      up();
      el.removeEventListener('pointerdown', onDown);
      el.removeEventListener('pointermove', onMove);
      el.removeEventListener('pointerup', up);
      el.removeEventListener('pointercancel', up);
      el.removeEventListener('lostpointercapture', up);
      el.removeEventListener('contextmenu', onMenu);
      el.removeEventListener('wheel', onWheel);
      window.removeEventListener('blur', onHide);
      document.removeEventListener('visibilitychange', onHide);
      window.removeEventListener('pagehide', onHide);
    };
  }, [p.id, me.busy]);
  return html`
    <div ref=${wrap} class="touch">
      ${p.status !== 'offline' && html`<${Screen} id=${p.id} focus=${true} />`}
      <${ScreenNote} p=${p} />
    </div>`;
}

function Keys({ p, me }) {
  const key = (k) => () => !me.busy && hub.key(k);
  return html`
    <div class="keys">
      <span class="live"><i></i>${t('consoleLive')}</span>
      <button class="ibtn" title=${t('consoleKeyBack')} aria-label=${t('consoleKeyBack')} onClick=${key('back')}><${Icon} name="back" /></button>
      <button class="ibtn" title=${t('consoleKeyHome')} aria-label=${t('consoleKeyHome')} onClick=${key('home')}><${Icon} name="home" /></button>
      ${p.platform === 'android' && html`
        <button class="ibtn" title=${t('consoleKeyRecents')} aria-label=${t('consoleKeyRecents')} onClick=${key('recents')}><${Icon} name="recents" /></button>`}
    </div>`;
}

const post = (id, what) => act(`/api/phones/${encodeURIComponent(id)}/${what}`).catch(() => {});

function Drawer({ p, groups, me, narrow, onClose, onBig, openNeeds }) {
  const d = useData(`/api/phones/${encodeURIComponent(p.id)}`, ['phones', 'tasks', 'needs']);
  const names = groups.filter((g) => g.members.includes(p.id)).map((g) => g.name);
  return html`
    <aside class="drawer" aria-label=${p.name}>
      <div class="dh">
        <span class=${'dot ' + p.status}></span><b class="ell">${p.name}</b>
        <span class="sp"></span>
        ${!narrow && html`<button class="ibtn" title=${t('consoleBigView')} aria-label=${t('consoleBigView')} onClick=${onBig}><${Icon} name="expand" /></button>`}
        <button class="ibtn" aria-label=${t('consoleClose')} onClick=${onClose}><${Icon} name="x" /></button>
      </div>
      <div class="db scroll">
        <div class="stage">
          <div class="ph" style="--w:220px"><div class="scr fit"><${TouchScreen} p=${p} me=${me} /></div></div>
          ${p.status !== 'offline' && html`<${Keys} p=${p} me=${me} />`}
        </div>
        <${Callout} p=${p} openNeeds=${openNeeds} />
        <div class="facts">
          ${p.task && html`
            <span>${t('consoleFactTask')}</span><span>${p.task.title}</span>
            <span>${t('consoleFactAgent')}</span><span>${p.task.agent}</span>`}
          <span>${t('consoleFactStatus')}</span><span>${p.line}</span>
          ${d?.battery && html`
            <span>${t('consoleFactBattery')}</span>
            <span class="meter"><i><b style=${`width:${d.battery.Level}%`}></b></i>${d.battery.Level}%${d.battery.Charging ? ' · ' + t('consoleCharging') : ''}${d.battery.TempC > 0 ? ` · ${Math.round(d.battery.TempC)}°C` : ''}</span>`}
          ${d?.storage && d.storage.Total > 0 && html`
            <span>${t('consoleFactStorage')}</span><span>${t('consoleStorageFree', { free: gb(d.storage.Free), total: gb(d.storage.Total) })}</span>`}
          ${names.length > 0 && html`<span>${t('consoleFactGroups')}</span><span>${names.join(', ')}</span>`}
          ${p.tags.length > 0 && html`<span>${t('consoleFactTags')}</span><span class="chips">${p.tags.map((x) => html`<span class="tag">${x}</span>`)}</span>`}
        </div>
        ${d?.steps?.length > 0 && html`
          <details open>
            <summary>${t('consoleRecentSteps')}</summary>
            <div class="steps">
              ${d.steps.map((s, i) => html`
                <div class=${'step' + (i === 0 && p.task?.state === 'working' ? ' cur' : '') + (s.status === 'approval_pending' ? ' need' : '')}>
                  <time>${clock(s.at)}</time><span>${s.text}</span>
                </div>`)}
            </div>
          </details>`}
      </div>
      <div class="df">
        ${p.status === 'in_control'
          ? html`<button class="btn pri" disabled=${!!me.busy} onClick=${() => post(p.id, 'handback')}>${t('consoleHandBack')}</button>`
          : p.task && html`<button class="btn" disabled=${!!me.busy} onClick=${() => post(p.id, 'takeover')}>${t('consoleTakeOver')}</button>`}
        <span class="sp"></span>
        ${p.task && html`<button class="btn red" disabled=${!!me.busy} onClick=${() => post(p.id, 'stop')}>${t('consoleStop')}</button>`}
      </div>
    </aside>`;
}

function Callout({ p, openNeeds }) {
  if (p.need && p.need !== 'setup' && p.need !== 'unlock') {
    return html`
      <div class="callout amb">
        <div class="t1">${label(p)}</div>
        <div class="q c2">${t('consoleCalloutNeeds')}</div>
        <button class="btn sm" onClick=${openNeeds}>${t('consoleOpenNeeds')}</button>
      </div>`;
  }
  if (p.status === 'locked' || p.need === 'unlock') {
    return html`
      <div class="callout amb">
        <div class="t1">${t('consoleTileLocked')}</div>
        <div class="q c2">${p.unlock ? t('consoleCalloutLocked') : t('consoleCalloutLockedByHand')}</div>
        ${p.unlock && html`<button class="btn sm" onClick=${() => post(p.id, 'unlock')}>${t('consoleUnlock')}</button>`}
      </div>`;
  }
  if (p.status === 'needs_setup' || p.need === 'setup') {
    return html`<div class="callout amb"><div class="t1">${t('consoleTileSetup')}</div><div class="q c2">${t('consoleCalloutSetup')}</div></div>`;
  }
  if (p.status === 'in_control') {
    return html`<div class="callout you"><div class="t1">${t('consoleTileInControl')}</div><div class="q c2">${t('consoleCalloutInControl')}</div></div>`;
  }
  return null;
}

function Big({ p, me, onClose }) {
  return html`
    <div class="scrim big-scrim" onClick=${onClose}></div>
    <div class="big" role="dialog" aria-label=${p.name}>
      <div class="bigscr"><div class="scr fit"><${TouchScreen} p=${p} me=${me} /></div></div>
      <div class="bigside">
        <div class="dh"><span class=${'dot ' + p.status}></span><b class="ell">${p.name}</b><span class="sp"></span>
          <button class="ibtn" aria-label=${t('consoleClose')} onClick=${onClose}><${Icon} name="x" /></button></div>
        <div class="c2 f13">${p.line}</div>
        ${p.status !== 'offline' && html`<${Keys} p=${p} me=${me} />`}
      </div>
    </div>`;
}

function SelBar({ ids, phones, groups, me, onSend, onClear }) {
  const [menu, setMenu] = useState('');
  const [tag, setTag] = useState('');
  const stop = async () => {
    for (const id of ids) {
      const p = phones.find((x) => x.id === id);
      if (p?.task) await post(id, 'stop');
    }
  };
  const join = async (g) => {
    setMenu('');
    await act(`/api/groups/${encodeURIComponent(g.id)}/members`, { add: ids }).catch(() => {});
  };
  const addTag = async (e) => {
    e.preventDefault();
    const name = tag.trim();
    if (!name) return;
    setMenu('');
    setTag('');
    for (const id of ids) {
      const p = phones.find((x) => x.id === id);
      if (!p || p.tags.includes(name)) continue;
      await act(`/api/phones/${encodeURIComponent(id)}/tags`, { tags: [...p.tags, name] }).catch(() => {});
    }
  };
  const allTags = [...new Set(phones.flatMap((p) => p.tags))].sort();
  return html`
    <div class="selbar" role="toolbar">
      <span>${t('consoleSelected', { count: ids.length })}</span>
      ${onSend && html`<button class="p" disabled=${!!me.busy} onClick=${() => onSend(ids)}>${t('consoleSendTask')}</button>`}
      ${ids.some((id) => phones.find((p) => p.id === id)?.task) && html`
        <button class="r" disabled=${!!me.busy} onClick=${stop}>${t('consoleStop')}</button>`}
      ${groups.length > 0 && html`<button disabled=${!!me.busy} onClick=${() => setMenu(menu === 'group' ? '' : 'group')}>${t('consoleAddToGroup')}</button>`}
      <button disabled=${!!me.busy} onClick=${() => setMenu(menu === 'tag' ? '' : 'tag')}>${t('consoleAddTag')}</button>
      <button aria-label=${t('consoleClearSelection')} title=${t('consoleClearSelection')} onClick=${onClear}><${Icon} name="x" /></button>
      ${menu === 'group' && html`
        <div class="pop up" role="menu">
          ${groups.map((g, i) => html`
            <button class="mi" role="menuitem" onClick=${() => join(g)}><i class="gsw" style=${`background:${groupColor(i)}`}></i>${g.name}</button>`)}
        </div>`}
      ${menu === 'tag' && html`
        <form class="pop up tagpop" onSubmit=${addTag}>
          <input class="field" autofocus placeholder=${t('consoleTagName')} value=${tag} maxlength="40"
            onInput=${(e) => setTag(e.currentTarget.value)} />
          ${allTags.length > 0 && html`<div class="chips">${allTags.map((x) => html`<button type="button" class="chip" onClick=${() => setTag(x)}>${x}</button>`)}</div>`}
          <button class="btn pri sm" type="submit">${t('consoleAddTag')}</button>
        </form>`}
    </div>`;
}

function gb(bytes) {
  return (bytes / 1e9).toFixed(bytes >= 1e11 ? 0 : 1);
}

function clock(at) {
  const d = new Date(at);
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}
