import { useEffect, useLayoutEffect, useRef, useState } from './vendor/hooks.mjs';
import { html, t, act } from './lib.js';
import { Icon } from './icons.js';

const SECTIONS = [
  ['approve', 'consoleNeedsApprove'],
  ['act', 'consoleNeedsAct'],
  ['rows', 'consoleNeedsRows'],
  ['computer', 'consoleNeedsComputer'],
];

// GUARD is how long, in ms, a card that just came up or moved takes no
// answer.
const GUARD = 500;

const needIDs = (it) => it.phones.map((p) => p.need).filter(Boolean);

// placeOf is a card and what its buttons act on and stand by.
const placeOf = (it) => (it ? JSON.stringify([it.key, it.phones.map((p) => [p.need, p.device, p.locked && p.unlock])]) : '');

// useGuard reports whether place came up less than GUARD ago; free, which
// it returns too, is a ref to a place that waits no longer.
function useGuard(place) {
  const free = useRef('');
  const [, draw] = useState(0);
  useEffect(() => {
    if (free.current !== place) free.current = null;
    const i = setTimeout(() => { free.current = place; draw((n) => n + 1); }, GUARD);
    return () => clearTimeout(i);
  }, [place]);
  return [free.current !== place, free];
}

// useNow is the time, a second at a time, while on.
function useNow(on) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!on) return;
    const i = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(i);
  }, [on]);
  return now;
}

function left(deadline, now) {
  if (!deadline) return '';
  const s = Math.max(0, Math.round((new Date(deadline).getTime() - now) / 1000));
  const m = Math.floor(s / 60);
  return m > 0 ? `${m}:${String(s % 60).padStart(2, '0')}` : `${s}s`;
}

const decide = (needs, decision, note = '') => act('/api/needs/decide', { needs, decision, note }).catch(() => {});
const row = (it, what, body) => act(`/api/jobs/${encodeURIComponent(it.job.id)}/rows/${it.row}/${what}`, body).catch(() => {});
const unlock = (device) => act(`/api/phones/${encodeURIComponent(device)}/unlock`).catch(() => {});

// answers are an item's Enter and Backspace answers; picked is the requests
// of the phones ticked, null for all.
function answers(it, picked) {
  if (it.section === 'computer') return {};
  const ids = needIDs(it).filter((id) => !picked || picked.includes(id));
  if (picked && ids.length === 0) return {};
  switch (it.kind) {
    case 'approval':
    case 'confirm':
      if (it.perPhone && it.phones.length > 1) return {};
      return { yes: () => decide(ids, 'allow_once'), no: () => decide(ids, 'deny') };
    case 'handoff':
      return it.phones.length === 1 ? { yes: () => decide(ids, 'allow_once') } : {};
    case 'held':
      return { yes: () => row(it, 'answer', { allow: true }), no: () => row(it, 'answer', { allow: false }) };
    case 'review':
      return it.typed ? {} : { yes: () => row(it, 'accept', { values: null }) };
  }
  return {};
}

// NeedsPanel is Needs you: the cards by section on the left, one of them on
// the right. The keys answer it only once the person chose it.
export function NeedsPanel({ data, narrow, me, onClose, openPhone }) {
  const items = data?.items ?? [];
  // cur is the card the person chose: its key, and its requests then.
  const [cur, setCur] = useState(null);
  const [picked, setPicked] = useState(null);
  const now = useNow(items.some((it) => it.deadline));
  const ordered = SECTIONS.flatMap(([sec]) => items.filter((it) => it.section === sec));
  const asked = picked ?? cur?.needs;
  const chosen = cur && ordered.find((it) => it.key === cur.key && (asked.length === 0 || needIDs(it).some((id) => asked.includes(id))));
  const shown = chosen ?? (narrow ? null : ordered[0]);
  const [held, free] = useGuard(placeOf(shown));
  const clear = () => { setCur(null); setPicked(null); };
  const list = useRef(null);
  const choose = (it) => {
    if (it.key === chosen?.key) return;
    // The narrow layout brings the card up under the finger.
    if (!narrow) free.current = placeOf(it);
    setCur({ key: it.key, needs: needIDs(it) });
    setPicked(null);
  };

  useEffect(() => { if (cur && !chosen) clear(); }, [cur, chosen]);
  // Before paint: a key never answers the card of the render before.
  useLayoutEffect(() => {
    const f = (e) => {
      if (e.target.closest('input, textarea, select')) return;
      const control = e.target.closest('button, a, summary, [tabindex]');
      if (e.key === 'Escape') { if (narrow && cur) clear(); else onClose(); return; }
      const step = e.key === 'ArrowDown' || e.key === 'j' ? 1 : e.key === 'ArrowUp' || e.key === 'k' ? -1 : 0;
      if (step) {
        e.preventDefault();
        const to = chosen ? ordered[ordered.indexOf(chosen) + step] : shown ?? ordered[0];
        if (!to) return;
        choose(to);
        list.current.querySelector(`[data-key="${CSS.escape(to.key)}"]`)?.focus();
      } else if (control && (!chosen || control.dataset.key !== chosen.key)) {
        return; // the button's own key
      } else if (chosen && !held && !e.repeat && !me.busy) {
        const a = answers(chosen, picked);
        if (e.key === 'Enter' && a.yes) { e.preventDefault(); a.yes(); }
        else if (e.key === 'Backspace' && a.no) { e.preventDefault(); a.no(); }
      }
    };
    window.addEventListener('keydown', f);
    return () => window.removeEventListener('keydown', f);
  }, [ordered, chosen, shown, held, picked, narrow, cur, me.busy]);

  return html`
    ${!narrow && html`<div class="scrim" onClick=${onClose}></div>`}
    <section class=${'npanel' + (narrow && shown ? ' detail' : '')} aria-label=${t('consoleNavNeeds')}>
      <div class="nlist">
        <div class="nlh">
          <span>${t('consoleNavNeeds')}</span><span class="sp"></span>
          ${!narrow && html`<button class="ibtn" aria-label=${t('consoleClose')} onClick=${onClose}><${Icon} name="x" /></button>`}
        </div>
        <div class="scroll nitems" ref=${list}>
          ${items.length === 0 && html`<div class="empty">${t('consoleNeedsNothing')}</div>`}
          ${SECTIONS.map(([sec, key]) => {
            const cards = items.filter((it) => it.section === sec);
            return cards.length > 0 && html`
              <div class="nsec">${t(key)}</div>
              ${cards.map((it) => html`
                <button key=${it.key} data-key=${it.key} class=${'ni' + (shown?.key === it.key ? ' on' : '') + (it.pay ? ' pay' : '')} onClick=${() => choose(it)}>
                  <div class="row"><b class="ell">${it.title}</b><span class="sp"></span>
                    ${it.deadline && html`<span class="clock num">${left(it.deadline, now)}</span>`}</div>
                  <div class="ell c3 f12">${[it.job?.title, phonesLine(it)].filter(Boolean).join(' · ')}</div>
                </button>`)}`;
          })}
        </div>
      </div>
      <div class="ndetail">
        ${shown && html`<${Detail} key=${shown.key} it=${shown} now=${now} me=${me} narrow=${narrow}
          held=${held} chosen=${!!chosen} choose=${() => choose(shown)}
          picked=${picked} setPicked=${setPicked} back=${clear} openPhone=${openPhone} />`}
      </div>
    </section>`;
}

function phonesLine(it) {
  if (it.phones.length === 1) return it.phones[0].name;
  return t('consoleOnPhones', { count: it.phones.length });
}

function Detail({ it, now, me, narrow, held, chosen, choose, picked, setPicked, back, openPhone }) {
  const a = answers(it, picked);
  const off = !!me.busy;
  const many = it.phones.length > 1;
  const sel = needIDs(it).filter((id) => !picked || picked.includes(id));
  const toggle = (p) => setPicked(sel.includes(p.need) ? sel.filter((id) => id !== p.need) : [...sel, p.need]);
  // The first press on a card chooses it; while held, it takes none.
  const press = (e) => {
    if (held) { e.preventDefault(); e.stopPropagation(); } else choose();
  };
  const none = it.phones.length > 0 && it.phones[0].need && sel.length === 0;
  const key = (cls, k) => chosen && html`<span class=${cls}>${k}</span>`;
  return html`
    <div class="ndh">
      ${narrow && html`<button class="ibtn" aria-label=${t('consoleBack')} onClick=${back}><${Icon} name="back" /></button>`}
      <div class="col">
        <div class="eyebrow">${it.job?.title ?? phonesLine(it)}${it.deadline ? ' · ' + t(it.kind === 'handoff' ? 'consoleEndsIn' : 'consoleDeniesIn', { time: left(it.deadline, now) }) : ''}</div>
        <h2>${it.title}</h2>
        ${it.detail && html`<div class="c2">${it.detail}</div>`}
      </div>
    </div>
    <div class="ndb scroll" onClickCapture=${press}>
      ${it.pay && many && html`<div class="callout red">${t('consoleNeedsPayEach')}</div>`}
      ${it.section === 'computer' && html`<div class="callout">${t('consoleNeedsOnComputer')}</div>`}
      ${it.kind === 'confirm' && it.diff && html`<${Diff} text=${it.diff} />`}
      ${it.kind === 'review' && html`<div class="c2">${t('consoleReviewFields', { fields: it.fields.join(', ') })}</div>
        ${it.typed && html`<div class="callout">${t('consoleReviewTyped')}</div>`}`}
      ${!many && it.phones[0]?.shot && html`<${Shot} p=${it.phones[0]} />`}
      ${it.phones.length > 0 && html`
        <div class="nphones">
          ${it.phones.map((p) => html`
            <div class="nphone" key=${p.need ?? p.device}>
              ${many && !it.perPhone && (it.kind === 'approval' || it.kind === 'confirm') && html`
                <input type="checkbox" checked=${sel.includes(p.need)} onChange=${() => toggle(p)} aria-label=${p.name} />`}
              <button class="link ell" onClick=${() => openPhone(p.device)}>${p.name}</button>
              ${p.row && html`<span class="c3 f12 ell">${t('consoleRow', { row: p.row })}</span>`}
              <span class="sp"></span>
              ${p.locked && p.unlock && html`<button class="btn sm" disabled=${off} onClick=${() => unlock(p.device)}>${t('consoleUnlock')}</button>`}
              ${p.locked && !p.unlock && it.kind !== 'approval' && html`<span class="c3 f12">${t('consoleUnlockOnPhone')}</span>`}
              ${many && it.perPhone && (it.kind === 'approval' || it.kind === 'confirm') && html`
                <button class="btn sm" disabled=${off} onClick=${() => decide([p.need], 'deny')}>${t('consoleDeny')}</button>
                <button class="btn sm pri" disabled=${off} onClick=${() => decide([p.need], 'allow_once')}>${t('consoleAllow')}</button>`}
              ${many && it.kind === 'handoff' && html`
                <button class="btn sm pri" disabled=${off} onClick=${() => decide([p.need], 'allow_once')}>${t('consoleDone')}</button>`}
            </div>`)}
        </div>`}
    </div>
    ${it.section !== 'computer' && html`<div class="actbar" onClickCapture=${press}>
      ${(a.no || none) && html`<button class="btn lg" disabled=${off || none} onClick=${a.no}>${t('consoleDeny')}${key('kbd', '⌫')}</button>`}
      <span class="sp"></span>
      ${(it.kind === 'approval' || it.kind === 'confirm') && it.allowTask && !it.perPhone && html`
        <button class="btn lg" disabled=${off || none} onClick=${() => decide(sel, 'allow_task')}>${t('consoleAllowTask')}</button>`}
      ${it.kind === 'handoff' && !many && !it.endsOnUnlock && html`
        <button class="btn lg" disabled=${off} onClick=${() => decide([it.phones[0].need], 'take_over')}>${t('consoleTakeOver')}</button>`}
      ${(a.yes || none) && html`<button class="btn lg pri" disabled=${off || none} onClick=${a.yes}>
        ${yesLabel(it, many, picked && sel)}${key('kbd inv', '⏎')}</button>`}
    </div>`}`;
}

function yesLabel(it, many, picked) {
  switch (it.kind) {
    case 'handoff': return t('consoleDone');
    case 'review': return t('consoleLooksRight');
  }
  if (many) return picked ? t('consoleAllowPicked', { count: picked.length }) : t('consoleAllowAll');
  return t('consoleAllow');
}

// Shot is the screen as the phone asked, with where the action goes.
function Shot({ p }) {
  const s = p.shot;
  const r = s.target;
  const box = r && r.W > 0 && r.H > 0;
  return html`
    <div class="shot">
      <img src=${`/api/needs/${encodeURIComponent(p.need)}/shot`} alt="" />
      <svg viewBox=${`0 0 ${s.w} ${s.h}`} preserveAspectRatio="none">
        ${box && html`<rect x=${r.X} y=${r.Y} width=${r.W} height=${r.H} rx="12" />`}
        ${(s.point.X || s.point.Y) && html`<circle cx=${s.point.X} cy=${s.point.Y} r=${Math.max(s.w, s.h) / 40} />`}
      </svg>
    </div>`;
}

function Diff({ text }) {
  const lines = text.replace(/\n$/, '').split('\n').slice(0, 400);
  return html`<pre class="diff">${lines.map((l) => html`<div class=${l.startsWith('+') ? 'add' : l.startsWith('-') ? 'del' : l.startsWith('@@') ? 'hunk' : ''}>${l || ' '}</div>`)}</pre>`;
}
