import { useEffect, useState } from './vendor/hooks.mjs';
import { html, t, act } from './lib.js';
import { Icon } from './icons.js';

const SECTIONS = [
  ['approve', 'consoleNeedsApprove'],
  ['act', 'consoleNeedsAct'],
  ['rows', 'consoleNeedsRows'],
  ['computer', 'consoleNeedsComputer'],
];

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

// primary and secondary are an item's Enter and Backspace answers.
function answers(it, picked) {
  if (it.section === 'computer') return {};
  const ids = (picked ?? it.phones).map((p) => p.need).filter(Boolean);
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

// NeedsPanel is Needs you: the cards by section on the left, the one
// chosen on the right.
export function NeedsPanel({ data, narrow, me, onClose, openPhone }) {
  const items = data?.items ?? [];
  const [cur, setCur] = useState('');
  const [picked, setPicked] = useState(null);
  const now = useNow(items.some((it) => it.deadline));
  const ordered = SECTIONS.flatMap(([sec]) => items.filter((it) => it.section === sec));
  const chosen = ordered.find((it) => it.key === cur) ?? (narrow ? null : ordered[0]);

  useEffect(() => setPicked(null), [chosen?.key]);
  useEffect(() => {
    const f = (e) => {
      if (e.target.closest('input, textarea, select')) return;
      if (e.key === 'Escape') { if (narrow && cur) setCur(''); else onClose(); return; }
      const i = ordered.findIndex((it) => it.key === chosen?.key);
      if (e.key === 'ArrowDown' || e.key === 'j') { e.preventDefault(); if (ordered[i + 1]) setCur(ordered[i + 1].key); }
      else if (e.key === 'ArrowUp' || e.key === 'k') { e.preventDefault(); if (i > 0) setCur(ordered[i - 1].key); }
      else if (chosen && !me.busy) {
        const a = answers(chosen, picked);
        if (e.key === 'Enter' && a.yes) { e.preventDefault(); a.yes(); }
        else if (e.key === 'Backspace' && a.no) { e.preventDefault(); a.no(); }
      }
    };
    window.addEventListener('keydown', f);
    return () => window.removeEventListener('keydown', f);
  }, [ordered, chosen, picked, narrow, cur, me.busy]);

  return html`
    ${!narrow && html`<div class="scrim" onClick=${onClose}></div>`}
    <section class=${'npanel' + (narrow && chosen ? ' detail' : '')} aria-label=${t('consoleNavNeeds')}>
      <div class="nlist">
        <div class="nlh">
          <span>${t('consoleNavNeeds')}</span><span class="sp"></span>
          ${!narrow && html`<button class="ibtn" aria-label=${t('consoleClose')} onClick=${onClose}><${Icon} name="x" /></button>`}
        </div>
        <div class="scroll nitems">
          ${items.length === 0 && html`<div class="empty">${t('consoleNeedsNothing')}</div>`}
          ${SECTIONS.map(([sec, key]) => {
            const list = items.filter((it) => it.section === sec);
            return list.length > 0 && html`
              <div class="nsec">${t(key)}</div>
              ${list.map((it) => html`
                <button class=${'ni' + (chosen?.key === it.key ? ' on' : '') + (it.pay ? ' pay' : '')} onClick=${() => setCur(it.key)}>
                  <div class="row"><b class="ell">${it.title}</b><span class="sp"></span>
                    ${it.deadline && html`<span class="clock num">${left(it.deadline, now)}</span>`}</div>
                  <div class="ell c3 f12">${[it.job?.title, phonesLine(it)].filter(Boolean).join(' · ')}</div>
                </button>`)}`;
          })}
        </div>
      </div>
      <div class="ndetail">
        ${chosen && html`<${Detail} key=${chosen.key} it=${chosen} now=${now} me=${me} narrow=${narrow}
          picked=${picked} setPicked=${setPicked} back=${() => setCur('')} openPhone=${openPhone} />`}
      </div>
    </section>`;
}

function phonesLine(it) {
  if (it.phones.length === 1) return it.phones[0].name;
  return t('consoleOnPhones', { count: it.phones.length });
}

function Detail({ it, now, me, narrow, picked, setPicked, back, openPhone }) {
  const a = answers(it, picked);
  const off = !!me.busy;
  const many = it.phones.length > 1;
  const sel = picked ?? it.phones;
  const toggle = (p) => {
    const next = sel.includes(p) ? sel.filter((x) => x !== p) : [...sel, p];
    setPicked(next);
  };
  return html`
    <div class="ndh">
      ${narrow && html`<button class="ibtn" aria-label=${t('consoleBack')} onClick=${back}><${Icon} name="back" /></button>`}
      <div class="col">
        <div class="eyebrow">${it.job?.title ?? phonesLine(it)}${it.deadline ? ' · ' + t(it.kind === 'handoff' ? 'consoleEndsIn' : 'consoleDeniesIn', { time: left(it.deadline, now) }) : ''}</div>
        <h2>${it.title}</h2>
        ${it.detail && html`<div class="c2">${it.detail}</div>`}
      </div>
    </div>
    <div class="ndb scroll">
      ${it.pay && many && html`<div class="callout red">${t('consoleNeedsPayEach')}</div>`}
      ${it.section === 'computer' && html`<div class="callout">${t('consoleNeedsOnComputer')}</div>`}
      ${it.kind === 'confirm' && it.diff && html`<${Diff} text=${it.diff} />`}
      ${it.kind === 'review' && html`<div class="c2">${t('consoleReviewFields', { fields: it.fields.join(', ') })}</div>
        ${it.typed && html`<div class="callout">${t('consoleReviewTyped')}</div>`}`}
      ${!many && it.phones[0]?.shot && html`<${Shot} p=${it.phones[0]} />`}
      ${it.phones.length > 0 && html`
        <div class="nphones">
          ${it.phones.map((p) => html`
            <div class="nphone">
              ${many && !it.perPhone && (it.kind === 'approval' || it.kind === 'confirm') && html`
                <input type="checkbox" checked=${sel.includes(p)} onChange=${() => toggle(p)} aria-label=${p.name} />`}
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
    ${it.section !== 'computer' && html`<div class="actbar">
      ${a.no && html`<button class="btn lg" disabled=${off || sel.length === 0} onClick=${a.no}>${t('consoleDeny')}<span class="kbd">⌫</span></button>`}
      <span class="sp"></span>
      ${(it.kind === 'approval' || it.kind === 'confirm') && it.allowTask && !it.perPhone && html`
        <button class="btn lg" disabled=${off || sel.length === 0} onClick=${() => decide(sel.map((p) => p.need), 'allow_task')}>${t('consoleAllowTask')}</button>`}
      ${it.kind === 'handoff' && !many && !it.endsOnUnlock && html`
        <button class="btn lg" disabled=${off} onClick=${() => decide([it.phones[0].need], 'take_over')}>${t('consoleTakeOver')}</button>`}
      ${a.yes && html`<button class="btn lg pri" disabled=${off || sel.length === 0} onClick=${a.yes}>
        ${yesLabel(it, many, picked)}<span class="kbd inv">⏎</span></button>`}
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
