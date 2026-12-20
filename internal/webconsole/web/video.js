// The video of the phones the page shows, over one WebSocket (video.go).
// A <Screen> registers its canvas for a phone; the hub tells the server
// which phones are shown and which one the page uses (focus), decodes each
// stream with WebCodecs and draws every picture on the canvases of its
// phone. A phone that is shown but not live keeps the last picture.

const WATCH_AFTER = 300;
const PING_EVERY = 30000;
const MAX_QUEUE = 6;

class Hub {
  constructor() {
    this.canvases = new Map(); // id -> Set of canvases
    this.streams = new Map(); // n -> stream
    this.states = new Map(); // id -> 'live' | 'still' | 'error' | 'unsupported'
    this.watchers = new Set(); // functions told when a state changes
    this.focuses = []; // the phones views that take input ask for, the last one first
    this.ws = null;
    this.timer = 0;
    this.supported = 'VideoDecoder' in window && window.isSecureContext;
  }

  // attach shows the phone's pictures on canvas; it returns what stops
  // that.
  attach(id, canvas) {
    if (!this.canvases.has(id)) this.canvases.set(id, new Set());
    this.canvases.get(id).add(canvas);
    this.open();
    this.schedule();
    return () => {
      const set = this.canvases.get(id);
      set?.delete(canvas);
      if (set && set.size === 0) this.canvases.delete(id);
      this.schedule();
    };
  }

  // focus makes the phone the one the page uses, while no view asked for
  // another since; it returns what gives that up.
  focus(id) {
    const ask = { id };
    this.focuses.push(ask);
    this.schedule(0);
    return () => {
      this.focuses = this.focuses.filter((x) => x !== ask);
      this.schedule(0);
    };
  }

  focused() { return this.focuses[this.focuses.length - 1]?.id ?? ''; }

  state(id) { return this.states.get(id) ?? ''; }

  // follow calls fn whenever a phone's state changes; it returns what
  // stops that.
  follow(fn) {
    this.watchers.add(fn);
    return () => this.watchers.delete(fn);
  }

  setState(id, st) {
    if (this.states.get(id) === st) return;
    this.states.set(id, st);
    this.watchers.forEach((fn) => fn());
  }

  open() {
    if (this.ws || !this.supported) return;
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/video`);
    ws.binaryType = 'arraybuffer';
    this.ws = ws;
    let ping;
    ws.onopen = () => {
      this.sendWatch();
      ping = setInterval(() => this.send({ type: 'ping' }), PING_EVERY);
    };
    ws.onmessage = (e) => (typeof e.data === 'string' ? this.onText(JSON.parse(e.data)) : this.onFrame(e.data));
    ws.onclose = () => {
      clearInterval(ping);
      for (const n of [...this.streams.keys()]) this.drop(n, 'still');
      this.ws = null;
      if (this.canvases.size > 0) setTimeout(() => this.open(), 2000);
    };
  }

  send(m) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(m));
  }

  schedule(after = WATCH_AFTER) {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.sendWatch(), after);
  }

  sendWatch() {
    const ids = [...this.canvases.keys()];
    const focus = this.focused();
    this.send({ type: 'watch', ids, focus: ids.includes(focus) ? focus : '' });
  }

  onText(m) {
    switch (m.type) {
      case 'open':
        this.streams.set(m.n, { id: m.id, decoder: null, turn: 0, w: 0, h: 0 });
        break;
      case 'config':
        this.configure(m);
        break;
      case 'still':
      case 'ended':
        this.drop(m.n, 'still');
        break;
      case 'error':
        this.drop(m.n, 'error');
        break;
      case 'busy':
        this.onBusy?.();
        break;
    }
  }

  async configure(m) {
    const s = this.streams.get(m.n);
    if (!s) return;
    const description = Uint8Array.from(atob(m.description), (c) => c.charCodeAt(0));
    const cfg = { codec: m.codec, description, codedWidth: m.width, codedHeight: m.height, optimizeForLatency: true };
    let ok = false;
    try {
      ok = (await VideoDecoder.isConfigSupported(cfg)).supported;
    } catch {}
    if (this.streams.get(m.n) !== s) return;
    if (!ok) {
      this.drop(m.n, 'unsupported');
      return;
    }
    s.decoder?.close();
    s.decoder = new VideoDecoder({
      output: (frame) => this.draw(s, frame),
      error: () => {
        s.decoder = null;
        this.send({ type: 'keyframe', n: m.n });
      },
    });
    s.decoder.configure(cfg);
    s.waitKey = true;
    this.setState(s.id, 'live');
  }

  onFrame(buf) {
    const v = new DataView(buf);
    const n = v.getUint16(0);
    const s = this.streams.get(n);
    if (!s?.decoder || s.decoder.state !== 'configured') return;
    const flags = v.getUint8(2);
    const key = (flags & 1) === 1;
    if (s.waitKey && !key) return;
    if (s.decoder.decodeQueueSize > MAX_QUEUE) {
      s.waitKey = true;
      this.send({ type: 'keyframe', n });
      return;
    }
    s.waitKey = false;
    s.turn = (flags >> 1) & 3;
    const timestamp = Number(v.getBigUint64(3));
    try {
      s.decoder.decode(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp, data: new Uint8Array(buf, 11) }));
    } catch {
      s.waitKey = true;
      this.send({ type: 'keyframe', n });
    }
  }

  draw(s, frame) {
    const turn = s.turn;
    const fw = frame.displayWidth, fh = frame.displayHeight;
    const uw = turn % 2 ? fh : fw, uh = turn % 2 ? fw : fh;
    for (const c of this.canvases.get(s.id) ?? []) {
      const scale = Math.min(1, (c.clientWidth * devicePixelRatio) / uw || 1);
      const cw = Math.max(1, Math.round(uw * scale)), ch = Math.max(1, Math.round(uh * scale));
      if (c.width !== cw || c.height !== ch) {
        c.width = cw;
        c.height = ch;
      }
      c.dataset.turn = turn;
      c.style.aspectRatio = `${uw} / ${uh}`;
      const g = c.getContext('2d');
      g.save();
      g.translate(cw / 2, ch / 2);
      g.rotate((turn * Math.PI) / 2);
      const dw = (turn % 2 ? ch : cw), dh = (turn % 2 ? cw : ch);
      g.drawImage(frame, -dw / 2, -dh / 2, dw, dh);
      g.restore();
    }
    frame.close();
  }

  drop(n, st) {
    const s = this.streams.get(n);
    if (!s) return;
    this.streams.delete(n);
    if (s.decoder && s.decoder.state !== 'closed') s.decoder.close();
    if (![...this.streams.values()].some((x) => x.id === s.id)) this.setState(s.id, st);
  }

  // input sends the focused phone a touch or a key.
  touch(a, x, y, turn) { this.send({ type: 'touch', a, x, y, turn }); }
  key(key) { this.send({ type: 'key', key }); }
}

export const hub = new Hub();
