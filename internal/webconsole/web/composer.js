import { useEffect, useRef, useState } from './vendor/hooks.mjs';
import { html, t, act, upload, changed, useData } from './lib.js';
import { Icon } from './icons.js';

const enc = encodeURIComponent;

// PICTURE_TYPES are the pictures a message takes.
const PICTURE_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp'];
const isPicture = (f) => PICTURE_TYPES.includes(f.type) || /\.(png|jpe?g|gif|webp)$/i.test(f.name);

const LEVEL_KEY = {
  off: 'consoleReasonOff', minimal: 'consoleReasonMinimal', low: 'consoleReasonLow', medium: 'consoleReasonMedium',
  high: 'consoleReasonHigh', xhigh: 'consoleReasonXHigh', max: 'consoleReasonMax',
};
const LEVEL_TAG = { minimal: 'MN', low: 'L', medium: 'M', high: 'H', xhigh: 'XH', max: 'MX' };
const levelName = (l) => (LEVEL_KEY[l] ? t(LEVEL_KEY[l]) : l);

const MODES = ['read_only', 'rules', 'auto', 'full'];
const MODE_KEY = { read_only: 'consoleModeReadOnly', rules: 'consoleModeRules', auto: 'consoleModeAuto', full: 'consoleModeFull' };
const MODE_ICON = { read_only: 'eye', rules: 'shieldok', auto: 'bolt', full: 'shieldx' };
const modeName = (m) => t(MODE_KEY[m] ?? 'consoleModeAuto');
const modeDesc = (m, askRules) => ({
  read_only: t('consoleModeReadOnlyDesc'), rules: t('consoleModeRulesDesc', { count: askRules }),
  auto: t('consoleModeAutoDesc'),
}[m] ?? t('consoleModeFullDesc'));

const num = (n) => new Intl.NumberFormat(document.documentElement.lang || undefined).format(n);

// tokenCount is a number of tokens, short: 1M, 1.5M, 272K, 900.
function tokenCount(n) {
  if (n >= 999500) return String(Math.round(n / 1e5) / 10) + 'M';
  if (n >= 1000) return String(Math.floor((n + 500) / 1000)) + 'K';
  return String(n);
}

const usd = (v) => t('consoleDollars', { amount: String(v) });

// meterOf is the meter of a conversation's context cx on a model whose
// window is window, when the conversation does not know it.
function meterOf(cx, window) {
  const used = cx?.tokens ?? 0;
  if (cx?.window > 0) window = cx.window;
  if (used <= 0 && !(window > 0)) return null;
  const m = { label: tokenCount(used), numbers: t('consoleContextTokens', { used: num(used) }), basis: '', pct: 0 };
  if (window > 0) {
    m.pct = Math.min(100, Math.floor(used * 100 / window));
    m.label = m.pct + '%';
    m.numbers = t('consoleContextUsed', { used: num(used), window: num(window) });
  }
  if (used > 0) m.basis = t(cx.estimated ? 'consoleContextEstimated' : 'consoleContextLast');
  return m;
}

// chosenSkills are the names of the person's skills of mine a conversation
// may use: the draft's choice (all when it made none), or the one on its
// way to the conversation, else the conversation's own.
function chosenSkills(draft, conv, mine) {
  const names = draft ?? conv?.skills;
  if (!names) return mine.map((s) => s.name);
  return mine.filter((s) => names.includes(s.name)).map((s) => s.name);
}

function match(q, ...words) {
  q = q.trim().toLowerCase();
  return !q || words.join(' ').toLowerCase().includes(q);
}

// Box is where the person writes, as the app's box on All phones: a new
// conversation with the agent, skills, mode and model chosen, a message
// to the running one, or the next of one that ended; with the phones it
// is about, pictures, and files and long pasted text where the
// conversation takes them.
export function Box({ id, chat: c, phones, me, onStarted }) {
  const cp = useData('/api/composer', ['composer', 'chats']);
  const [text, setText] = useState('');
  const [to, setTo] = useState([]);
  const [pics, setPics] = useState([]);
  const [files, setFiles] = useState([]);
  const [pasted, setPasted] = useState([]);
  const [skills, setSkills] = useState(null);
  const [mode, setMode] = useState('');
  const [agent, setAgent] = useState('');
  const [menu, setMenu] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const area = useRef();
  const picInput = useRef();
  const fileInput = useRef();
  const seq = useRef(0);

  const running = !!c?.running;
  const goesOn = !!c && !c.loading && (c.running || c.continuable);
  const first = !id || (!!c && !c.loading && !goesOn);
  const newOnly = !!id && first;
  const conv = !first && c?.box ? c : null;
  const agents = cp?.agents ?? [];
  const agentName = agents.some((a) => a.name === agent) ? agent : agents[0]?.name;
  const takesFiles = first ? !!agents.find((a) => a.name === agentName)?.files : !!conv?.box.files;
  const model = first ? cp?.ask : conv?.box.model;
  const lim = cp?.limits ?? { images: 4, imageBytes: 5 << 20, files: 20, fileBytes: 20 << 20, pasted: 20000 };
  const off = !!me.busy;
  const online = phones.filter((p) => p.status !== 'offline');

  // A choice of skills on its way to the conversation shows until the
  // conversation has it.
  useEffect(() => { if (conv) setSkills(null); }, [conv?.box.skills.join('\n')]);

  const close = () => setMenu('');
  const toggleMenu = (name) => setMenu(menu === name ? '' : name);
  const uploading = pics.some((p) => !p.id) || files.some((f) => !f.id) || pasted.some((p) => !p.id);
  const has = !!text.trim() || pics.length > 0 || files.length > 0 || pasted.length > 0;
  const can = has && !busy && !off && !uploading;

  // put uploads what is added and gives it its id, or takes it out and
  // says why not.
  const put = (kind, file, setList) => {
    const key = ++seq.current;
    upload(kind, file.name || kind, file).then(
      (uid) => setList((l) => l.map((x) => (x.key === key ? { ...x, id: uid } : x))),
      (e) => { setList((l) => l.filter((x) => x.key !== key)); setErr(e.detail || t('consoleFailed')); });
    return key;
  };
  const addPictures = (list) => {
    let why = '';
    const room = lim.images - pics.length;
    const add = [];
    for (const f of list) {
      if (!isPicture(f) || f.size > lim.imageBytes) { why ||= t('consolePictureBad', { name: f.name }); continue; }
      if (add.length >= room) { why = t('consolePicturesMax', { count: lim.images }); break; }
      add.push(f);
    }
    setErr(why);
    setPics((l) => [...l, ...add.map((f) => ({ key: put('picture', f, setPics), url: URL.createObjectURL(f), name: f.name }))]);
    area.current?.focus();
  };
  const addFiles = (list) => {
    let why = '';
    const room = lim.files - files.length - pasted.length;
    const add = [];
    for (const f of list) {
      if (f.size > lim.fileBytes) { why ||= t('consoleFileBad', { name: f.name, mb: lim.fileBytes >> 20 }); continue; }
      if (add.length >= room) { why = t('consoleFilesMax', { count: lim.files }); break; }
      add.push(f);
    }
    setErr(why);
    setFiles((l) => [...l, ...add.map((f) => ({ key: put('file', f, setFiles), name: f.name }))]);
    area.current?.focus();
  };
  // A drop takes pictures as pictures, and the rest as files where the
  // conversation takes them, else as pictures, which they are not.
  const addDropped = (list) => {
    const all = [...list];
    const others = takesFiles ? all.filter((f) => !isPicture(f)) : [];
    addPictures(all.filter((f) => !others.includes(f)));
    if (others.length) addFiles(others);
  };
  const onPaste = (e) => {
    const items = [...(e.clipboardData?.files ?? [])].filter(isPicture);
    if (items.length) { e.preventDefault(); addPictures(items); return; }
    const pastedText = e.clipboardData?.getData('text/plain') ?? '';
    if (takesFiles && [...pastedText].length > lim.pasted) {
      e.preventDefault();
      if (files.length + pasted.length >= lim.files) { setErr(t('consoleFilesMax', { count: lim.files })); return; }
      setPasted((l) => [...l, { key: put('pasted', new Blob([pastedText], { type: 'text/plain' }), setPasted), chars: [...pastedText].length }]);
    }
  };
  const removePic = (key) => setPics((l) => l.filter((p) => { if (p.key === key) URL.revokeObjectURL(p.url); return p.key !== key; }));

  const send = async () => {
    if (!can) return;
    setBusy(true);
    const body = { text, phones: to, images: pics.map((p) => p.id), files: files.map((f) => f.id), pasted: pasted.map((p) => p.id) };
    try {
      if (first) {
        onStarted((await act('/api/chats', { ...body, agent: agentName, skills, mode })).id);
        setSkills(null);
        setMode('');
      } else {
        await act(`/api/chats/${enc(id)}/messages`, body);
      }
      pics.forEach((p) => URL.revokeObjectURL(p.url));
      setText(''); setTo([]); setPics([]); setFiles([]); setPasted([]); setErr('');
    } catch {}
    setBusy(false);
  };
  const stop = () => act(`/api/chats/${enc(id)}/stop`).catch(() => {});

  const toggle = (pid) => setTo(to.includes(pid) ? to.filter((x) => x !== pid) : [...to, pid]);
  const nameOf = (pid) => phones.find((p) => p.id === pid)?.name || pid;
  const scope = to.length ? t('consoleChatToPhones', { count: to.length }) : t('consoleChatToAll');

  const notes = [newOnly && html`<div class="bnote" role="status">${t('consoleNewOnly')}</div>`,
    err && html`<div class="bnote bad" role="status">${err}</div>`].filter(Boolean);
  const chips = to.length + files.length + pasted.length > 0;

  return html`
    ${notes.length > 0 && html`<div class="bnotes">${notes}</div>`}
    <div class=${'box' + (off ? ' off' : '') + (menu ? ' open' : '')}
      onKeyDown=${(e) => {
        if (e.key !== 'Escape') return;
        if (menu) { e.stopPropagation(); close(); } else if (running) { e.stopPropagation(); stop(); }
      }}
      onDragOver=${(e) => { if (!off && e.dataTransfer?.types.includes('Files')) e.preventDefault(); }}
      onDrop=${(e) => { if (off || !e.dataTransfer?.files.length) return; e.preventDefault(); addDropped(e.dataTransfer.files); }}>
      ${chips && html`<div class="bchips">
        ${to.map((pid) => html`<${Chip} icon="phone" text=${nameOf(pid)} onRemove=${() => toggle(pid)} />`)}
        ${files.map((f) => html`<${Chip} icon="attach" text=${f.name} wait=${!f.id} onRemove=${() => setFiles((l) => l.filter((x) => x.key !== f.key))} />`)}
        ${pasted.map((p) => html`<${Chip} icon="attach" text=${t('consolePasted', { count: p.chars })} wait=${!p.id}
          onRemove=${() => setPasted((l) => l.filter((x) => x.key !== p.key))} />`)}
      </div>`}
      ${pics.length > 0 && html`<div class="bchips">${pics.map((p, i) => html`
        <span class=${'thumb' + (p.id ? '' : ' wait')} title=${p.name}>
          <img src=${p.url} alt=${t('consolePicture', { number: i + 1 })} />
          <button class="tx" aria-label=${t('consoleRemove') + ' ' + t('consolePicture', { number: i + 1 })} onClick=${() => removePic(p.key)}><${Icon} name="x" /></button>
        </span>`)}</div>`}
      <textarea ref=${area} class="boxin" rows="2" placeholder=${t(id && !newOnly ? 'consoleChatReplyHint' : 'consoleChatAskHint')} value=${text}
        disabled=${off} onInput=${(e) => setText(e.currentTarget.value)} onPaste=${onPaste}
        onKeyDown=${(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(); } }}></textarea>
      <div class="btool">
        ${menu && html`<div class="veil" onClick=${close}></div>`}
        <span class="tw">
          <button class=${'tbtn' + (menu === 'phones' ? ' on' : '')} aria-label=${scope} title=${scope} aria-haspopup="menu" aria-expanded=${menu === 'phones'}
            disabled=${off || !online.length} onClick=${() => toggleMenu('phones')}><${Icon} name="phone" /></button>
          ${menu === 'phones' && html`
            <div class="pop up" role="menu">${online.map((p) => html`
              <button class="mi" role="menuitemcheckbox" aria-checked=${to.includes(p.id)} onClick=${() => toggle(p.id)}>
                <${Icon} name="phone" /><span class="ell">${p.name}</span>${to.includes(p.id) && html`<span class="ck"><${Icon} name="check" /></span>`}
              </button>`)}</div>`}
        </span>
        <span class="tw">
          <button class=${'tbtn' + (menu === 'attach' ? ' on' : '')} aria-label=${t('consoleAttach')} title=${t('consoleAttach')} aria-haspopup="menu"
            aria-expanded=${menu === 'attach'} disabled=${off} onClick=${() => toggleMenu('attach')}><${Icon} name="attach" /></button>
          ${menu === 'attach' && html`
            <div class="pop up mw240" role="menu">
              <${Row} icon="pic" name=${t('consolePictures')} desc=${t('consolePicturesUpTo', { count: lim.images })} disabled=${pics.length >= lim.images}
                onClick=${() => { close(); picInput.current.click(); }} />
              ${takesFiles && html`<${Row} icon="attach" name=${t('consoleFiles')} desc=${t('consoleFilesUpTo', { mb: lim.fileBytes >> 20 })}
                onClick=${() => { close(); fileInput.current.click(); }} />`}
            </div>`}
          <input ref=${picInput} type="file" multiple hidden accept=${PICTURE_TYPES.join(',')}
            onChange=${(e) => { addPictures(e.currentTarget.files); e.currentTarget.value = ''; }} />
          <input ref=${fileInput} type="file" multiple hidden onChange=${(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = ''; }} />
        </span>
        ${cp?.skills && (first || conv) && html`<${SkillsButton} cp=${cp} conv=${conv} draft=${skills} open=${menu === 'skills'} off=${off}
          onToggle=${() => toggleMenu('skills')} onSet=${(names) => {
            setSkills(names);
            if (conv) act(`/api/chats/${enc(id)}/skills`, { skills: names }).catch(() => setSkills(null));
          }} />`}
        ${model && html`<${ReasonButton} model=${model} open=${menu === 'reason'} onToggle=${() => toggleMenu('reason')} onPick=${(l) => {
          close();
          if (conv) act(`/api/chats/${enc(id)}/thinking`, { level: l }).catch(() => {});
          else act('/api/composer/thinking', { level: l }).then(() => changed('composer'), () => {});
        }} />`}
        ${cp && (first || conv) && !conv?.box.readOnly && html`<${ModeButton} cp=${cp} conv=${conv} draft=${mode} open=${menu === 'mode'}
          onToggle=${() => toggleMenu('mode')} onPick=${(m) => {
            close();
            if (conv) act(`/api/chats/${enc(id)}/mode`, { mode: m }).catch(() => {});
            else setMode(m);
          }} />`}
        ${first && agents.length >= 2 && html`
          <span class="tw">
            <button class=${'cbtn' + (menu === 'agent' ? ' on' : '')} title=${t('consoleAgent')} aria-haspopup="menu" aria-expanded=${menu === 'agent'}
              disabled=${off} onClick=${() => toggleMenu('agent')}><span class="ell">${agentName}</span></button>
            ${menu === 'agent' && html`
              <div class="pop up" role="menu">${agents.map((a) => html`
                <button class="mi" role="menuitemradio" aria-checked=${a.name === agentName} onClick=${() => { setAgent(a.name); close(); }}>
                  <span class="ell">${a.name}</span>${a.name === agentName && html`<span class="ck"><${Icon} name="check" /></span>`}
                </button>`)}</div>`}
          </span>`}
        ${model && html`<${ModelChip} cp=${cp} model=${model} open=${menu === 'model'} onToggle=${() => toggleMenu('model')} onPick=${(g, m) => {
          close();
          if (conv) act(`/api/chats/${enc(id)}/model`, { provider: g.id, model: m.id }).catch(() => {});
          else act('/api/composer/model', { provider: g.id, model: m.id }).then(() => changed('composer'), () => {});
        }} />`}
        <${Meter} m=${meterOf(conv?.box.context, model?.window ?? 0)} open=${menu === 'meter'} onToggle=${() => toggleMenu('meter')} />
        <span class="sp"></span>
        ${running && html`<button class="sbtn stop" aria-label=${t('consoleStop')} title=${t('consoleStop') + '  Esc'} disabled=${off} onClick=${stop}><i></i></button>`}
        ${(!running || has) && html`
          <button class="sbtn" aria-label=${t('consoleChatSend')} title=${t('consoleChatSend')} disabled=${!can} onClick=${send}><${Icon} name="up" /></button>`}
      </div>
    </div>`;
}

// Chip is something added to the message, with a × that takes it out.
function Chip({ icon, text, wait, onRemove }) {
  return html`
    <span class=${'dchip' + (wait ? ' wait' : '')}><${Icon} name=${icon} /><span class="ell">${text}</span>
      <button class="dx" aria-label=${t('consoleRemove') + ' ' + text} onClick=${onRemove}><${Icon} name="x" /></button></span>`;
}

// Row is a row of a menu of the box: an icon, a name and a line under it.
function Row({ icon, name, desc, disabled, onClick }) {
  return html`
    <button class="mr" role="menuitem" disabled=${disabled} onClick=${onClick}>
      <${Icon} name=${icon} /><span class="mt"><b class="ell">${name}</b>${desc && html`<small class="ell">${desc}</small>`}</span>
    </button>`;
}

// Pick is a row of a menu that picks one of several: its icon, its name
// in bold and what it does, and a check, after note, on the one chosen.
function Pick({ icon, amber, name, about, note, on, onClick }) {
  return html`
    <button class=${'mr pk' + (on ? ' on' : '')} role="menuitemradio" aria-checked=${on} onClick=${onClick}>
      <span class=${amber ? 'amb' : ''}><${Icon} name=${icon} /></span>
      <span class="mt"><b class="ell">${name}</b><small>${about}</small></span>
      ${note && html`<small class="nt">${note}</small>`}
      ${on && html`<span class="ck"><${Icon} name="check" /></span>`}
    </button>`;
}

// Search is the search field at the top of a menu of the box, which takes
// the keyboard as the menu opens.
function Search({ label, value, onInput }) {
  const ref = useRef();
  useEffect(() => ref.current?.focus(), []);
  return html`<input ref=${ref} class="field msearch" type="search" placeholder=${label} aria-label=${label} value=${value}
    onInput=${(e) => onInput(e.currentTarget.value)} />`;
}

// Head is the head of a menu of the box.
function Head({ icon, title, about, children }) {
  return html`
    <div class="mh"><${Icon} name=${icon} /><span class="mt"><b class="ell">${title}</b>${about && html`<small>${about}</small>`}</span>${children}</div>`;
}

// SkillsButton is the skills a conversation may use: a new one's (the
// draft's) or the one the box goes on with. The person's skills that are
// on have a check box each; the guides that come with Automan are always
// checked.
function SkillsButton({ cp, conv, draft, open, off, onToggle, onSet }) {
  const [q, setQ] = useState('');
  const mine = cp.skills;
  const chosen = chosenSkills(draft, conv?.box, mine);
  const shown = mine.filter((s) => match(q, s.name, s.description));
  const guides = cp.guides.filter((g) => match(q, g.app, g.id, ...(g.names ?? [])));
  const flip = (name) => onSet(chosen.includes(name) ? chosen.filter((n) => n !== name) : [...chosen, name]);
  return html`
    <span class="tw">
      <button class=${'tbtn' + (open ? ' on' : '')} aria-label=${t('consoleSkills')} title=${t('consoleSkills')} aria-haspopup="menu"
        aria-expanded=${open} disabled=${off && !conv} onClick=${onToggle}><${Icon} name="magic" /></button>
      ${open && html`
        <div class="pop up mw320 col">
          <${Head} icon="magic" title=${t('consoleSkills')}>
            ${mine.length > 0 && html`<span class="mlinks">
              <button class="ml" disabled=${chosen.length >= mine.length} onClick=${() => onSet(mine.map((s) => s.name))}>${t('consoleSkillsAll')}</button><i></i>
              <button class="ml" disabled=${chosen.length === 0} onClick=${() => onSet([])}>${t('consoleSkillsClear')}</button></span>`}
          </${Head}>
          <${Search} label=${t('consoleSkillsSearch')} value=${q} onInput=${setQ} />
          <div class="mscroll">
            ${shown.length > 0 && html`<div class="msec"><${Icon} name="person" />${t('consoleSkillsPersonal')}</div>`}
            ${shown.map((s) => html`
              <label class="mr sk">
                <input type="checkbox" checked=${chosen.includes(s.name)} onChange=${() => flip(s.name)} /><span class="tick"><${Icon} name="check" /></span>
                <span class="mt"><b class="ell">${s.name}</b>${s.description && html`<small class="ell">${s.description}</small>`}</span>
              </label>`)}
            ${guides.length > 0 && html`<div class="msec"><${Icon} name="book" />${t('consoleSkillsBuiltIn')}</div>`}
            ${guides.map((g) => {
              const ids = [...new Set([...(g.android ?? []), ...(g.ios ?? [])])];
              return html`
                <div class="mr sk locked">
                  <span class="tick"><${Icon} name="check" /></span>
                  <span class="mt"><b class="ell">${g.app}</b><small class=${'ell' + (ids.length ? ' mono' : '')}>${ids.length ? ids.join(', ') : t('consoleSkillBuiltIn')}</small></span>
                </div>`;
            })}
            ${shown.length + guides.length === 0 && html`<div class="mnone">${t('consoleSkillsNoMatch')}</div>`}
          </div>
          <div class="mfoot"><small>${t('consoleSkillsCount', { count: chosen.length + cp.guides.length })}</small></div>
        </div>`}
    </span>`;
}

// ReasonButton is how much the model thinks: the level its requests go at
// on its corner, which opens the menu of the levels the model has;
// disabled for a model that does not reason.
function ReasonButton({ model, open, onToggle, onPick }) {
  const on = model.reasoning;
  const tag = on ? LEVEL_TAG[model.thinking] : '';
  const tip = on ? t('consoleReasoningLevel', { level: levelName(model.thinking) }) : t('consoleReasoning');
  return html`
    <span class="tw">
      <button class=${'tbtn' + (open ? ' on' : '')} aria-label=${t('consoleReasoning')} aria-description=${tip} title=${tip} aria-haspopup="menu"
        aria-expanded=${open} disabled=${!on} onClick=${onToggle}><${Icon} name="bulb" />${tag && html`<span class="lvl">${tag}</span>`}</button>
      ${open && html`
        <div class="pop up mw280 col" role="menu">
          <${Head} icon="bulb" title=${t('consoleReasoning')} about=${t('consoleReasoningAbout')} />
          ${model.levels.map((l) => html`<${Pick} icon=${l === 'off' ? 'forbid' : 'bulb'} name=${levelName(l)}
            about=${t(LEVEL_KEY[l] + 'About')} on=${l === model.thinking} onClick=${() => onPick(l)} />`)}
        </div>`}
    </span>`;
}

// ModeButton is the conversation's permission mode: a new one's is the
// draft's, which it starts in; the one the box goes on with changes from
// its next action.
function ModeButton({ cp, conv, draft, open, onToggle, onPick }) {
  const followed = cp.mode, agent = cp.modeAgent;
  const set = conv ? !!conv.box.modeSet : !!draft;
  const cur = conv ? conv.box.mode : draft || followed;
  const tip = t('consoleModeLevel', { mode: modeName(cur) });
  return html`
    <span class="tw">
      <button class=${'tbtn' + (open ? ' on' : '') + (cur === 'full' ? ' amb' : '')} aria-label=${t('consoleMode')} aria-description=${tip} title=${tip}
        aria-haspopup="menu" aria-expanded=${open} onClick=${onToggle}><${Icon} name=${MODE_ICON[cur] ?? 'bolt'} /></button>
      ${open && html`
        <div class="pop up mw280 col" role="menu">
          <${Head} icon="shield" title=${t('consoleMode')} about=${t('consoleModeAbout')} />
          ${MODES.map((m) => html`<${Pick} icon=${MODE_ICON[m]} amber=${m === 'full'} name=${modeName(m)} about=${modeDesc(m, cp.askRules)}
            note=${m === cur && !set ? t('consoleModeFollowing') : ''} on=${m === cur} onClick=${() => onPick(m)} />`)}
          <div class="mfoot">
            ${set && html`<div class="fr"><small>${t('consoleModeChosen')}</small>
              <button class="ml" onClick=${() => onPick('')}>${agent ? t('consoleModeFollowAgent', { agent }) : t('consoleModeFollow')}</button></div>`}
            <div class="fr"><small>${agent ? t('consoleModeAgent', { agent, mode: modeName(followed) }) : t('consoleModeDefault', { mode: modeName(followed) })}</small></div>
          </div>
        </div>`}
    </span>`;
}

// Logo is a provider's letter on a tile.
function Logo({ name, small }) {
  return html`<span class=${'plogo' + (small ? ' sm' : '')} aria-hidden="true">${[...(name || '?')][0].toUpperCase()}</span>`;
}

// ModelChip is the model Automan works with: its provider's letter and
// its name, which opens the menu of the models to choose from.
function ModelChip({ cp, model, open, onToggle, onPick }) {
  const [q, setQ] = useState('');
  const groups = (cp?.providers ?? []).map((g) => ({
    ...g, models: g.models.filter((m) => match(q, m.name) || match(q, m.id) || match(q, g.name)),
  })).filter((g) => g.models.length > 0);
  return html`
    <span class="tw shrink">
      <button class=${'cbtn' + (open ? ' on' : '')} aria-haspopup="menu" aria-expanded=${open} title=${model.name} onClick=${onToggle}>
        ${model.providerName && html`<${Logo} name=${model.providerName} />`}<span class="ell">${model.name}</span><span class="chev"><${Icon} name="chevd" /></span>
      </button>
      ${open && html`
        <div class="pop up mw300 col">
          <${Search} label=${t('consoleModelsSearch')} value=${q} onInput=${setQ} />
          <div class="mscroll tall" role="menu">
            ${groups.map((g) => html`
              <div class="mgrp"><${Logo} name=${g.name} small />${g.name}</div>
              ${g.models.map((m) => html`<${ModelRow} m=${m} on=${g.id === model.provider && m.id === model.model} onClick=${() => onPick(g, m)} />`)}`)}
            ${groups.length === 0 && html`<div class="mnone">${t('consoleModelsNoMatch')}</div>`}
          </div>
        </div>`}
    </span>`;
}

// ModelRow is a model of the menu: its name and ID; whether it reads
// pictures and reasons, its window and its price a million tokens in and
// out, the cache's in its tooltip.
function ModelRow({ m, on, onClick }) {
  const p = m.price;
  const tip = p ? [p.cacheRead > 0 && t('consoleCacheRead', { price: usd(p.cacheRead) }),
    p.cacheWrite > 0 && t('consoleCacheWrite', { price: usd(p.cacheWrite) })].filter(Boolean).join(' · ') : '';
  const caps = [m.pictures && t('consoleModelPictures'), m.reasoning && t('consoleModelReasoning'),
    m.window > 0 && t('consoleModelWindow', { size: tokenCount(m.window) })].filter(Boolean).join(' · ');
  return html`
    <button class=${'mr pk md' + (on ? ' on' : '')} role="menuitemradio" aria-checked=${on} aria-description=${caps} title=${tip} onClick=${onClick}>
      <span class="mt">
        <span class="r1"><b class="ell">${m.name}</b>${m.named && html`<span class="sp"></span><code class="ell">${m.id}</code>`}</span>
        <span class="r2">
          ${m.pictures && html`<${Icon} name="pic" />`}${m.reasoning && html`<${Icon} name="bulb" />`}
          ${m.window > 0 && html`<small>${tokenCount(m.window)}</small>`}
          ${p && html`<small class="ell">${usd(p.input)} / ${usd(p.output)}</small>`}
        </span>
      </span>
      ${on && html`<span class="ck"><${Icon} name="check" /></span>`}
    </button>`;
}

// Meter is how much of its model's window the conversation fills: a
// gauge and the share, the numbers in its tooltip, which a click keeps
// open.
function Meter({ m, open, onToggle }) {
  if (!m) return null;
  return html`
    <span class="tw">
      <button class=${'mbtn' + (open ? ' on' : '') + (m.pct >= 80 ? ' amb' : '')} aria-label=${t('consoleContext')} aria-description=${m.numbers}
        title=${open ? '' : m.numbers} onClick=${onToggle}><${Icon} name="gauge" /><span>${m.label}</span></button>
      ${open && html`
        <div class="pop up mtip" role="status"><b>${t('consoleContext')}</b><span>${m.numbers}</span>${m.basis && html`<small>${m.basis}</small>`}</div>`}
    </span>`;
}
