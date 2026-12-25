import { useEffect, useRef, useState } from './vendor/hooks.mjs';
import { html, t, act, useData } from './lib.js';
import { Icon } from './icons.js';
import { Box } from './composer.js';

const enc = encodeURIComponent;

// ChatPage is the assistant of all phones: its conversations, the one
// open, and the box.
export function ChatPage({ sub, narrow, phones, me, openPhone, onSend }) {
  const list = useData('/api/chats', ['chats']);
  const chats = list?.chats ?? [];
  const [showList, setShowList] = useState(false);
  const open = (id) => { location.hash = '#/chat/' + enc(id); setShowList(false); };
  return html`
    <div class="chatpage">
      ${(!narrow || showList) && html`
        <aside class="chatlist">
          <button class="btn pri" onClick=${() => { location.hash = '#/chat'; setShowList(false); }}><${Icon} name="plus" />${t('consoleChatNew')}</button>
          <div class="scroll">
            ${chats.map((c) => html`
              <a class=${'chi' + (c.id === sub ? ' on' : '')} href=${'#/chat/' + enc(c.id)} onClick=${() => setShowList(false)}>
                <span class="ell">${c.title || t('consoleChatUntitled')}</span>${c.running && html`<span class="dot working"></span>`}
              </a>`)}
          </div>
        </aside>`}
      ${(!narrow || !showList) && html`
        <${Thread} key=${sub} id=${sub} phones=${phones} me=${me} narrow=${narrow} onList=${() => setShowList(true)}
          onStarted=${open} openPhone=${openPhone} onSend=${onSend} />`}
    </div>`;
}

function Thread({ id, phones, me, narrow, onList, onStarted, openPhone, onSend }) {
  const c = useData(id ? `/api/chats/${enc(id)}` : null, ['chats', 'jobs']);
  const live = useData(c?.running ? `/api/chats/${enc(id)}/live` : null, ['stream', 'chats']);
  const end = useRef();
  useEffect(() => end.current?.scrollIntoView({ block: 'end' }), [c?.items?.length, live?.text]);
  return html`
    <section class="thread">
      ${narrow && html`<div class="thead"><button class="ibtn" aria-label=${t('consoleChatHistory')} onClick=${onList}><${Icon} name="side" /></button>
        <b class="ell">${c?.title || t('consoleChatNew')}</b></div>`}
      <div class="tbody scroll">
        <div class="tcol">
          ${!id && html`<div class="empty">${t('consoleChatHint')}</div>`}
          ${c?.loading && html`<div class="empty">${t('consoleChatOpening')}</div>`}
          ${c?.items?.map((it) => html`<${Item} key=${it.id} it=${it} live=${live} openPhone=${openPhone} me=${me} onSend=${onSend} />`)}
          <div ref=${end}></div>
        </div>
      </div>
      <${Box} id=${id} chat=${c} phones=${phones} me=${me} onStarted=${onStarted} />
    </section>`;
}

function Item({ it, live, openPhone, me, onSend }) {
  switch (it.kind) {
    case 'day':
      return html`<div class="tday">${new Date(it.at).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })}</div>`;
    case 'person':
      return html`<div class="msg me"><div class="bub">${it.text}${it.phones > 0 && html`<div class="f12 sub">${t('consoleOnPhones', { count: it.phones })}</div>`}</div></div>`;
    case 'agent':
      return html`<div class="msg"><div class="bub">${it.text}</div></div>`;
    case 'reply':
      return it.text ? html`<div class="reply">${it.text}</div>` : null;
    case 'run':
      return html`
        <div class="run">
          ${(it.steps ?? []).map((s) => html`
            ${s.note && html`<div class="note">${s.note}</div>`}
            <div class=${'sline' + (s.failed ? ' bad' : '')}><i></i>${s.text}</div>`)}
          ${it.live && live && (live.text || live.thinking || live.compacting) && html`
            <div class="note livetext">${live.text || (live.compacting ? t('consoleChatCompacting') : t('consoleChatThinking'))}</div>`}
          ${it.live && html`<div class="sline now"><i></i>${t('consoleChatWorking')}</div>`}
        </div>`;
    case 'card':
      return it.job ? html`<${JobCard} id=${it.job} me=${me} onSend=${onSend} />` : html`
        <div class="ccard">
          ${(it.tasks ?? []).map((x) => html`
            <div class="ctask">
              <button class="link ell" onClick=${() => openPhone(x.phone)}>${x.name || x.phone}</button>
              <span class="ell c2 f13">${x.words}</span><span class="sp"></span>
              <span class=${'chip-s ' + taskTone(x.state)}>${t(taskKey(x.state))}</span>
            </div>`)}
        </div>`;
    case 'compaction':
      return html`<div class="tday">${t('consoleChatCompacted')}</div>`;
  }
  return null;
}

const taskTone = (s) => ({ running: 'running', needs_you: 'held', done: 'done', failed: 'failed', cancelled: 'stopped', skipped: 'stopped' }[s] ?? 'queued');
const taskKey = (s) => ({
  running: 'consoleRowRunning', needs_you: 'consoleRowHeld', done: 'consoleRowDone', failed: 'consoleRowFailed',
  cancelled: 'consoleRowStopped', skipped: 'consoleRowSkipped',
}[s] ?? 'consoleRowQueued');

// JobCard is a batch task the assistant proposed or started.
function JobCard({ id, me, onSend }) {
  const j = useData(`/api/jobs/${enc(id)}`, ['jobs']);
  const [busy, setBusy] = useState('');
  if (!j) return null;
  const run = (name, what) => async () => {
    setBusy(name);
    await act(`/api/jobs/${enc(id)}/${what}`).catch(() => {});
    setBusy('');
  };
  const off = !!me.busy || !!busy;
  return html`
    <div class="ccard">
      <div class="row"><b class="ell">${j.title}</b><span class="sp"></span><span class=${'chip-s ' + j.state}>${t(j.state === 'proposed' ? 'consoleJobProposed' : 'consoleJobRowsDone', { done: j.done, rows: j.rows })}</span></div>
      ${j.text && html`<div class="c2 f13 clamp">${j.text}</div>`}
      <div class="row wrap">
        ${j.state === 'proposed' ? html`
          <button class="btn sm" disabled=${off} onClick=${run('discard', 'discard')}>${t('consoleJobDiscard')}</button>
          ${j.compose && html`<button class="btn sm" disabled=${off} onClick=${() => onSend({ edit: j })}>${t('consoleJobEdit')}</button>`}
          <span class="sp"></span>
          <button class=${'btn sm pri' + (busy === 'confirm' ? ' busy' : '')} disabled=${off} onClick=${run('confirm', 'confirm')}>
            ${t(j.trial ? 'consoleJobStartTrial' : 'consoleJobStart')}</button>` : html`
          <span class="sp"></span><a class="btn sm" href=${'#/tasks/' + enc(id)}>${t('consoleOpenTask')}</a>`}
      </div>
    </div>`;
}
