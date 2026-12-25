import { h } from './vendor/preact.mjs';
import { useEffect, useState } from './vendor/hooks.mjs';
import htm from './vendor/htm.mjs';

export const html = htm.bind(h);

let lang = null;
let messages = {};
let plurals;

export async function loadStrings() {
  const r = await get('/api/strings');
  lang = r.lang;
  messages = r.messages;
  plurals = new Intl.PluralRules(lang);
  document.documentElement.lang = lang;
}

// t formats the message key, in ICU MessageFormat: {name}, and
// {name, plural, …} and {name, select, …} with their cases.
export function t(key, args = {}) {
  const msg = messages[key];
  if (msg === undefined) return lang === null ? '' : key;
  return format(msg, args, null);
}

function format(msg, args, n) {
  let out = '';
  for (let i = 0; i < msg.length; i++) {
    const c = msg[i];
    if (c === "'") {
      const end = msg.indexOf("'", i + 1);
      if (end === i + 1) { out += "'"; i++; continue; }
      if (end > i && '{}#'.includes(msg[i + 1])) { out += msg.slice(i + 1, end); i = end; continue; }
      out += c;
    } else if (c === '#' && n !== null) {
      out += new Intl.NumberFormat(lang).format(n);
    } else if (c === '{') {
      const end = closing(msg, i);
      out += arg(msg.slice(i + 1, end), args);
      i = end;
    } else {
      out += c;
    }
  }
  return out;
}

function closing(msg, start) {
  let depth = 0;
  for (let i = start; i < msg.length; i++) {
    if (msg[i] === '{') depth++;
    else if (msg[i] === '}' && --depth === 0) return i;
  }
  return msg.length;
}

function arg(body, args) {
  const [name, kind, ...rest] = body.split(',');
  const v = args[name.trim()];
  if (kind === undefined) return v === undefined ? '' : String(v);
  const k = kind.trim();
  const cases = parseCases(rest.join(','));
  if (k === 'plural') {
    const n = Number(v);
    const c = cases['=' + n] ?? cases[plurals.select(n)] ?? cases.other ?? '';
    return format(c, args, n);
  }
  if (k === 'select') return format(cases[String(v)] ?? cases.other ?? '', args, null);
  if (k === 'number') return new Intl.NumberFormat(lang).format(Number(v));
  return v === undefined ? '' : String(v);
}

function parseCases(s) {
  const out = {};
  let i = 0;
  while (i < s.length) {
    const open = s.indexOf('{', i);
    if (open < 0) break;
    const sel = s.slice(i, open).trim();
    const end = closing(s, open);
    out[sel] = s.slice(open + 1, end);
    i = end + 1;
  }
  return out;
}

export class HTTPError extends Error {
  constructor(status, reason, detail) {
    super(reason || String(status));
    this.status = status;
    this.reason = reason;
    this.detail = detail;
  }
}

export async function get(path) {
  const r = await fetch(path, { headers: { Accept: 'application/json' } });
  return answer(r);
}

export async function post(path, body = {}, method = 'POST') {
  const r = await fetch(path, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  return answer(r);
}

// upload sends a picture, file or pasted text the box attaches, and
// returns its id.
export async function upload(kind, name, blob) {
  const q = new URLSearchParams({ kind, name });
  const r = await fetch('/api/uploads?' + q, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: blob });
  return (await answer(r)).id;
}

async function answer(r) {
  const body = await r.json().catch(() => null);
  if (!r.ok) throw new HTTPError(r.status, body?.error, body?.detail);
  return body;
}

const listeners = {};

// KINDS are the changes the event stream tells of.
const KINDS = ['phones', 'tasks', 'needs', 'jobs', 'chats', 'schedules', 'stream'];

// on calls fn whenever the console says kind changed; it returns what
// stops that.
export function on(kind, fn) {
  (listeners[kind] ??= new Set()).add(fn);
  return () => listeners[kind].delete(fn);
}

// changed tells the page's own listeners that kind changed.
export function changed(kind) { listeners[kind]?.forEach((fn) => fn()); }

// connect keeps the event stream open, and tells online whether it is.
export function connect(online) {
  let es, retry, closed = false;
  const open = () => {
    es = new EventSource('/api/events');
    es.onopen = () => online(true);
    es.onerror = () => {
      online(false);
      if (es.readyState === EventSource.CLOSED && !closed) retry = setTimeout(open, 5000);
    };
    for (const kind of KINDS) {
      es.addEventListener(kind, () => listeners[kind]?.forEach((fn) => fn()));
    }
  };
  open();
  return () => { closed = true; clearTimeout(retry); es.close(); };
}

// useData returns what path answers, fetched again whenever one of kinds
// changes, and undefined until the first answer. A fetch that fails keeps
// the last answer.
export function useData(path, kinds = []) {
  const [data, setData] = useState(undefined);
  useEffect(() => {
    if (!path) { setData(undefined); return; }
    let live = true, again = false, busy = false;
    const load = async () => {
      if (busy) { again = true; return; }
      busy = true;
      try {
        const d = await get(path);
        if (live) setData(d);
      } catch {}
      busy = false;
      if (again && live) { again = false; load(); }
    };
    load();
    const offs = kinds.map((k) => on(k, load));
    return () => { live = false; offs.forEach((f) => f()); };
  }, [path, kinds.join()]);
  return data;
}

const toasts = new Set();

// toast shows msg for a few seconds.
export function toast(msg) { toasts.forEach((fn) => fn(msg)); }

// useToast returns the message to show now, '' for none.
export function useToast() {
  const [msg, setMsg] = useState('');
  useEffect(() => {
    let timer;
    const fn = (m) => { setMsg(m); clearTimeout(timer); timer = setTimeout(() => setMsg(''), 3500); };
    toasts.add(fn);
    return () => { toasts.delete(fn); clearTimeout(timer); };
  }, []);
  return msg;
}

// act runs a change, and toasts what went wrong.
export async function act(path, body, method = 'POST') {
  try {
    return await post(path, body, method);
  } catch (e) {
    toast(e.reason === 'busy' ? t('consoleBusyRefused') : (e.detail || t('consoleFailed')));
    throw e;
  }
}
