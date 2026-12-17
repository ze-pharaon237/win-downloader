// Tracker : transforme les instantanés du backend (≈10 par seconde, en octets)
// en données prêtes à dessiner pour un visualiseur découpé en N « cellules ».
//
// - owner[i] : connexion qui a apporté la cellule i (-1 = pas encore reçue) ;
// - at[i]    : instant de réception (performance.now), pour l'effet « chaud » ;
// - entre deux instantanés, la position de chaque tête est extrapolée avec son débit,
//   ce qui rend l'animation fluide à 60 i/s avec seulement 10 messages par seconde ;
// - events   : partages de plage, coupures, reprises, changements d'état.
import { clamp, isActive } from './util.js';

export class Tracker {
  constructor(cells) {
    this.cells = cells;
    this.gen = 0;
    this.clear();
  }

  clear() {
    this.id = null;
    this.snap = null;
    this.owner = new Int8Array(this.cells).fill(-1);
    this.at = new Float64Array(this.cells);
    this.fresh = [];
    this.events = [];
    this.conns = new Map();
    this.prevState = null;
    this.snapAt = 0;
    this.gen++;
  }

  get k() { return this.snap && this.snap.size > 0 ? this.cells / this.snap.size : 0; }
  cellOf(byte) { return Math.min(this.cells - 1, Math.max(0, Math.floor(byte * this.k))); }

  ingest(snap, now = performance.now()) {
    if (!snap) { if (this.id !== null) this.clear(); return; }
    const first = snap.id !== this.id;
    if (first) { this.clear(); this.id = snap.id; }
    this.snap = snap;
    this.snapAt = now;
    const rebuild = this.prevState === 'checking' && snap.state !== 'checking';
    if (this.prevState !== snap.state) {
      this.events.push({ type: 'state', from: this.prevState, to: snap.state });
      this.prevState = snap.state;
    }
    if (!(snap.size > 0)) return;
    // Après le contrôle du raccord, une partie a pu reculer : on repart des positions confirmées.
    if (rebuild) { this.owner.fill(-1); this.gen++; }

    const cur = new Map();
    for (const s of snap.segments) if (!s.done) cur.set(s.conn, s);
    for (const c of snap.conns) {
      const prev = this.conns.get(c.id), seg = cur.get(c.id) || null;
      if (prev && seg && prev.segStart !== null && prev.segStart !== seg.start)
        this.events.push({ type: 'steal', conn: c.id, from: this.cellOf(Math.max(0, prev.headByte - 1)), to: this.cellOf(seg.start) });
      if (prev && prev.state !== 'retry' && c.state === 'retry') this.events.push({ type: 'drop', conn: c.id });
      if (prev && prev.state === 'retry' && c.state === 'active') this.events.push({ type: 'reconnect', conn: c.id });
      this.conns.set(c.id, { id: c.id, state: c.state, speed: c.speed, retryIn: c.retryIn, seg,
        segStart: seg ? seg.start : null, headByte: seg ? seg.pos : prev ? prev.headByte : 0 });
    }
    // Un instantané d'un téléchargement déjà avancé ne doit pas « flasher » : réception datée dans le passé.
    const t = first || rebuild ? now - 1e5 : now;
    for (const s of snap.segments) this.mark(s, s.done ? s.end : s.pos, t);
  }

  // Marque les cellules de la plage s reçues jusqu'à l'octet upto (règle du milieu de cellule).
  mark(s, upto, t) {
    if (s.conn < 0) return; // partie encore libre : colorée quand une connexion la prendra
    const k = this.k;
    const a = Math.max(0, Math.ceil(s.start * k - .5)), b = Math.min(this.cells, Math.ceil(Math.min(upto, s.end) * k - .5));
    for (let i = a; i < b; i++) {
      if (this.owner[i] < 0) { this.owner[i] = s.conn; this.at[i] = t; this.fresh.push(i); }
    }
  }

  // Position extrapolée (octets) de la tête d'une connexion.
  headPos(c, now) {
    if (!c.seg) return c.headByte;
    if (c.state !== 'active' || this.snap.state !== 'downloading') return c.seg.pos;
    return Math.min(c.seg.end, c.seg.pos + c.speed * Math.min(.4, (now - this.snapAt) / 1000));
  }

  // À appeler à chaque image : avance les cellules reçues selon l'extrapolation.
  frame(now) {
    if (!this.snap || !this.k || this.snap.state !== 'downloading') return;
    for (const c of this.conns.values()) if (c.seg && c.state === 'active') this.mark(c.seg, this.headPos(c, now), now);
  }

  heads(now) {
    const out = [];
    if (!this.snap || !this.k || this.snap.state !== 'downloading') return out;
    for (const c of this.conns.values()) {
      if (!c.seg || c.state === 'idle') continue;
      const p = this.headPos(c, now);
      out.push({ id: c.id, state: c.state, speed: c.speed, retryIn: c.retryIn,
        cell: p * this.k, endCell: c.seg.end * this.k, startCell: c.seg.start * this.k });
    }
    return out;
  }

  // Plages réservées mais pas encore reçues : [from, to) en cellules.
  territories(now) {
    const out = [];
    if (!this.snap || !this.k || this.snap.state !== 'downloading') return out;
    for (const c of this.conns.values()) {
      if (!c.seg) continue;
      out.push({ conn: c.id, state: c.state, from: Math.ceil(this.headPos(c, now) * this.k), to: Math.ceil(c.seg.end * this.k - .5) });
    }
    return out;
  }

  progress(now) {
    const s = this.snap;
    if (!s || !(s.size > 0)) return 0;
    if (s.state === 'done' || s.state === 'verifying') return 1;
    let r = 0;
    for (const c of this.conns.values()) if (c.seg) r += this.headPos(c, now) - c.seg.pos;
    return clamp((s.received + r) / s.size);
  }

  // Pourcentage affiché, quel que soit l'état (en pause, en attente, en erreur : ce qui est reçu).
  pct(now = performance.now()) {
    const s = this.snap;
    if (!s || !(s.size > 0)) return 0;
    return s.state === 'verifying' || s.state === 'done' || s.state === 'moving' ? 100 : this.progress(now) * 100;
  }

  verifyFrac() {
    const s = this.snap;
    if (!s || !(s.size > 0)) return 0;
    if (s.state === 'done') return 1;
    return s.state === 'verifying' ? clamp(s.verified / s.size) : 0;
  }

  get state() { return this.snap ? this.snap.state : null; }
  get active() { return isActive(this.state); }
  drainFresh() { const f = this.fresh; this.fresh = []; return f; }
  drainEvents() { const e = this.events; this.events = []; return e; }
}
