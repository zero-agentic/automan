import { h } from './vendor/preact.mjs';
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
  constructor(status, reason) {
    super(reason || String(status));
    this.status = status;
    this.reason = reason;
  }
}

export async function get(path) {
  const r = await fetch(path, { headers: { Accept: 'application/json' } });
  return answer(r);
}

export async function post(path, body = {}) {
  const r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  return answer(r);
}

async function answer(r) {
  const body = await r.json().catch(() => null);
  if (!r.ok) throw new HTTPError(r.status, body?.error);
  return body;
}

const listeners = {};

// on calls fn whenever the console says kind changed; it returns what
// stops that.
export function on(kind, fn) {
  (listeners[kind] ??= new Set()).add(fn);
  return () => listeners[kind].delete(fn);
}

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
    for (const kind of ['phones', 'tasks', 'needs']) {
      es.addEventListener(kind, () => listeners[kind]?.forEach((fn) => fn()));
    }
  };
  open();
  return () => { closed = true; clearTimeout(retry); es.close(); };
}
