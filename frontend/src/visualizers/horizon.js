// Horizon (issue de la démo fort-4) : un trou noir et son disque d'accrétion, en WebGL2 brut.
// L'anneau des octets entoure le cœur ; chaque connexion est un bras de particules qui spirale
// vers sa tête de lecture ; le disque chauffe avec la progression ; à la fin, le cœur s'allume
// et une onde de choc souffle le disque. ~60 000 particules calculées par la carte graphique :
// par image, le processeur n'envoie que 4 Ko (l'anneau) et la position des têtes.
import { Tracker } from '../core/tracker.js';
import { clamp, ease, fmtSpeed, fracPct } from '../core/util.js';
import { t } from '../i18n/index.js';

const CELLS = 1024, ARC = .75, TAU = Math.PI * 2, MAXC = 16, PER = 2200, AMB = 26000, RC = .3;
const cellAng = x => x / CELLS * TAU - Math.PI / 2;

export default {
  id: 'horizon',
  label: 'Horizon',
  description: {
    fr: 'Un trou noir et son disque : un bras de particules par connexion, onde de choc à la fin. Le plus spectaculaire ; demande une carte graphique.',
    en: 'A black hole and its disc: one particle arm per connection, a shockwave at the end. The most spectacular; needs a graphics card.',
  },
  strings: {
    fr: { 'viz.horizon.hint': 'la souris incline le disque', 'viz.horizon.noGL': 'WebGL2 indisponible : choisis un autre visualiseur dans les réglages.' },
    en: { 'viz.horizon.hint': 'move the mouse to tilt the disc', 'viz.horizon.noGL': 'WebGL2 unavailable: pick another visualizer in the settings.' },
  },
  // Vignette de l'écran Réglages (SVG 120×60) ; var(--c0)… = couleurs des connexions du thème.
  preview: () => '<svg viewBox="0 0 120 60"><ellipse cx="60" cy="31" rx="50" ry="15" fill="none" stroke="var(--c0)" stroke-width="3" opacity=".8"/><ellipse cx="60" cy="31" rx="36" ry="10" fill="none" stroke="var(--c1)" stroke-width="1" opacity=".5"/><circle cx="60" cy="30" r="13" fill="#000" stroke="var(--c2)" stroke-width="1.5"/><circle cx="104" cy="35" r="3" fill="#fff"/></svg>',
  create,
};

const VS_FULL = `#version 300 es
void main(){vec2 v=vec2((gl_VertexID<<1)&2,gl_VertexID&2);gl_Position=vec4(v*2.-1.,0.,1.);}`;

const FS_BG = `#version 300 es
precision highp float;
uniform vec2 R; uniform float T,S,TILT,PROG,VER,CORE,BOOM,GLASS;
uniform vec3 DIN,DOUT,OKC;
uniform sampler2D CEL; uniform vec4 HEAD[16]; uniform vec3 HCOL[16];
out vec4 o;
float h21(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}
void main(){
  vec2 px=gl_FragCoord.xy-R*.5; px.y=-px.y;
  vec2 q=px/S, p=vec2(q.x,q.y/TILT);
  float r=length(p), rq=length(q);
  const float RC=${RC};
  float sh=h21(floor(gl_FragCoord.xy/2.));
  vec3 bg=mix(DIN,vec3(1.),.5)*step(.9975,sh)*(.3+.3*sin(T*1.5+sh*60.));
  bg+=DOUT*.16*exp(-rq*1.2);
  vec3 warm=mix(DOUT,DIN,smoothstep(1.5,.45,r));
  vec3 disk=warm*exp(-pow((r-.95)/.42,2.))*(.05+.28*PROG);
  float aa=fwidth(r)*1.5;
  float ring=1.-smoothstep(.06-aa,.06+aa,abs(r-1.));
  float fr=fract((atan(p.y,p.x)+1.5707963)/6.2831853);
  vec4 c=texture(CEL,vec2(fr,.5));
  vec3 rc=vec3(1.)*.04;
  if(c.a>.05&&c.a<.3) rc=c.rgb*.2;
  if(c.a>.5){float ht=(c.a-.55)/.45; rc=c.rgb*.95+DIN*ht*1.5;}
  if(VER>0.&&fr<VER) rc=OKC*.9+mix(OKC,vec3(1.),.7)*exp(-(VER-fr)*30.)*1.6*step(VER,.999);
  float sg=fract(fr*64.); rc*=.5+.5*smoothstep(0.,.05,sg)*smoothstep(1.,.95,sg);
  disk+=rc*ring;
  disk+=warm*(1.-smoothstep(0.,aa*1.5,abs(abs(r-1.)-.062)))*.14;
  float tk=(1.-smoothstep(0.,aa,abs(r-1.11)-.016))*step(fract(fr*128.),.16);
  disk+=mix(vec3(.12),DIN*.9,step(fr,PROG))*tk;
  for(int i=0;i<16;i++){
    vec4 hd=HEAD[i]; if(hd.y<.5) continue;
    vec2 hp=vec2(cos(hd.x),sin(hd.x)*TILT);
    float d=length(q-hp); vec3 hc=HCOL[i]; float k=hd.z;
    if(hd.y>1.5&&hd.y<2.5){hc=vec3(1.,.3,.24);k*=.45+.55*sin(T*14.);}
    disk+=hc*(exp(-d*d*2600.)*2.6+exp(-d*16.)*.22)*k+vec3(1.)*exp(-d*d*14000.)*k;
  }
  float e1=1.5/S, cm=smoothstep(RC+e1,RC-e1,rq);
  if(p.y<0.) disk*=1.-cm;
  vec3 col=bg*(1.-cm)+disk;
  vec3 cl=mix(mix(DOUT,DIN,.6),mix(DIN,vec3(1.),.7),smoothstep(RC,0.,rq))*(1.15+.1*sin(T*2.5));
  col=mix(col,cl,cm*CORE);
  col+=mix(DIN,DOUT,.3)*exp(-pow((rq-RC*1.015)/.0045,2.))*(.35+1.2*PROG+CORE);
  col+=DOUT*exp(-max(rq-RC,0.)*9.)*(1.-cm)*(.06+.22*PROG+.9*CORE);
  if(BOOM>0.){
    float sw=BOOM*3.;
    col+=DIN*exp(-pow((rq-RC-sw)/.025,2.))*(1.-BOOM)*1.6;
    col+=mix(DIN,DOUT,.5)*exp(-pow((r-1.-sw*1.3)/.05,2.))*(1.-BOOM)*1.2;
    col+=mix(DIN,vec3(1.),.5)*exp(-BOOM*7.)*.9;
  }
  vec3 c=1.-exp(-col*1.25);
  // fenêtre transparente : seule la lumière est opaque (alpha prémultiplié), le trou noir reste noir
  o=vec4(c,GLASS>.5?max(max(c.r,c.g),max(c.b,cm)):1.);
}`;

const VS_P = `#version 300 es
layout(location=0) in vec4 A;
uniform vec2 R; uniform float T,S,TILT,PROG,BOOM,DPR,FADE,AMBA,ARMS;
uniform vec3 DIN,DOUT;
uniform vec4 ARM[16]; uniform vec3 HCOL[16];
out vec3 vC;
void main(){
  vec2 p; vec3 c; float a, size;
  if(A.x<0.){
    float r0=mix(.36,2.1,pow(A.y,1.6));
    float w=.55/pow(r0,1.5);
    float an=A.z*6.2831853+T*w*(.5+.9*PROG);
    float r=r0+BOOM*BOOM*(1.5+A.w*3.);
    p=vec2(cos(an),sin(an))*r+vec2(0.,(A.w-.5)*.05);
    float ht=smoothstep(2.1,.35,r0);
    c=mix(DOUT*.6,DOUT,ht); c=mix(c,DIN,ht*ht*ht);
    a=(.12+.42*PROG)*(.35+.65*A.w)*(1.-smoothstep(0.,1.,BOOM))*AMBA;
    size=(1.+2.*A.w)*DPR;
  } else {
    vec4 m=ARM[int(A.x)];
    float s=fract(A.y+T*(.28+.22*m.x));
    float r=1.+1.6*(1.-s)*(1.-s);
    float an=m.z-(1.-s)*(1.2+A.w*.9);
    vec2 dir=vec2(cos(an),sin(an)), perp=vec2(-dir.y,dir.x);
    p=dir*r+perp*(fract(A.w*7.31)-.5)*.24*(1.-s);
    p+=dir*m.y*.35*s*fract(A.w*3.7);
    vec3 hc=HCOL[int(A.x)];
    a=step(A.z,m.x*ARMS)*m.w*.5;
    if(m.y>.5){hc=vec3(1.,.32,.25);a*=.4;}
    c=mix(hc,vec3(1.,.96,.9),pow(s,6.));
    a*=smoothstep(0.,.2,s)*(.5+.5*s)*(1.-FADE);
    size=(1.2+2.6*s*s+A.w)*DPR;
  }
  vec2 q=vec2(p.x,p.y*TILT);
  if(p.y<0.&&length(q)<${RC}) a=0.;
  vec2 scr=q*S; scr.y=-scr.y;
  gl_Position=vec4(scr/(R*.5),0.,1.);
  gl_PointSize=size;
  vC=c*a;
}`;

const FS_P = `#version 300 es
precision mediump float;
in vec3 vC; out vec4 o;
void main(){vec2 d=gl_PointCoord-.5; vec3 c=vC*exp(-dot(d,d)*14.); o=vec4(c,max(c.r,max(c.g,c.b)));}`;

function create(host, opts) {
  host.innerHTML = `<canvas class="vz-canvas"></canvas>
    <div class="hz-center"><div class="hz-pct"><span class="i">—</span><small></small></div><div class="hz-spd"><b>0,0</b> ${t('u.MBps')}</div></div>
    <div class="hz-ok"><svg viewBox="0 0 52 52"><path d="M13 27l9 9 18-19"/></svg></div>
    <div class="vz-hint">${t('viz.horizon.hint')}</div>`;
  const cv = host.querySelector('canvas');
  const gl = cv.getContext('webgl2', { antialias: false, alpha: true, premultipliedAlpha: true });
  const center = host.querySelector('.hz-center'), okEl = host.querySelector('.hz-ok');
  const pctI = host.querySelector('.hz-pct .i'), pctD = host.querySelector('.hz-pct small'), spdEl = host.querySelector('.hz-spd b');
  if (!gl) {
    host.insertAdjacentHTML('beforeend', `<div class="vz-empty">${t('viz.horizon.noGL')}</div>`);
    return { ingest() { }, setTheme() { }, setReduceMotion() { }, destroy() { host.innerHTML = ''; } };
  }

  const tr = new Tracker(CELLS);
  let theme = opts.theme, reduce = opts.reduceMotion, alive = true, raf = 0, last = performance.now(), clockT = 0;
  let tilt = .34, tiltT = .34, W = 0, H = 0, DPR = 1, S = 1, gen = -1, doneAt = -1, arcs = new Map(), conn = new Map();

  const sh = (t, src) => { const s = gl.createShader(t); gl.shaderSource(s, src); gl.compileShader(s); if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s)); return s; };
  const prog = (vs, fs) => {
    const p = gl.createProgram(); gl.attachShader(p, sh(gl.VERTEX_SHADER, vs)); gl.attachShader(p, sh(gl.FRAGMENT_SHADER, fs)); gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p));
    const u = {}, n = gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS);
    for (let i = 0; i < n; i++) { const nm = gl.getActiveUniform(p, i).name.replace('[0]', ''); u[nm] = gl.getUniformLocation(p, nm); }
    return { p, u };
  };
  const PB = prog(VS_FULL, FS_BG), PP = prog(VS_P, FS_P);
  const emptyVAO = gl.createVertexArray(), pVAO = gl.createVertexArray();
  gl.bindVertexArray(pVAO);
  const pdata = new Float32Array((MAXC * PER + AMB) * 4);
  let k = 0;
  for (let j = 0; j < MAXC; j++) for (let i = 0; i < PER; i++) { pdata[k++] = j; pdata[k++] = Math.random(); pdata[k++] = Math.random(); pdata[k++] = Math.random(); }
  for (let i = 0; i < AMB; i++) { pdata[k++] = -1; pdata[k++] = Math.random(); pdata[k++] = Math.random(); pdata[k++] = Math.random(); }
  const buf = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, buf); gl.bufferData(gl.ARRAY_BUFFER, pdata, gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 4, gl.FLOAT, false, 0, 0);
  gl.bindVertexArray(null);
  const tex = gl.createTexture(), texData = new Uint8Array(CELLS * 4);
  gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, CELLS, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, texData);
  for (const [p, v] of [[gl.TEXTURE_MIN_FILTER, gl.NEAREST], [gl.TEXTURE_MAG_FILTER, gl.NEAREST], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, p, v);
  const ARM = new Float32Array(64), HEAD = new Float32Array(64), HCOL = new Float32Array(48);
  const col3 = c => c.map(v => v / 255);
  const setColors = () => theme.rgb.forEach((c, i) => HCOL.set(col3(c), i * 3));
  setColors();

  function resize() {
    DPR = Math.min(2, devicePixelRatio || 1);
    const r = cv.getBoundingClientRect(); W = r.width; H = r.height;
    if (!W || !H) return;
    cv.width = Math.round(W * DPR); cv.height = Math.round(H * DPR);
    const s = Math.min(W * .34, H * .55); S = s * DPR;
    host.style.setProperty('--rc', (RC * s) + 'px');
  }
  const onMove = ev => { const r = host.getBoundingClientRect(); tiltT = .34 + ((ev.clientY - r.top) / r.height - .5) * .16; };
  host.addEventListener('pointermove', onMove);

  function fillTex(now) {
    texData.fill(0);
    for (const t of tr.territories(now)) {
      const c = theme.rgb[t.conn % 16];
      for (let i = Math.max(0, t.from); i < Math.min(CELLS, t.to); i++) { const k = i * 4; texData[k] = c[0]; texData[k + 1] = c[1]; texData[k + 2] = c[2]; texData[k + 3] = 30; }
    }
    for (let i = 0; i < CELLS; i++) {
      const o = tr.owner[i]; if (o < 0) continue;
      const k = i * 4, c = theme.rgb[o % 16], h = Math.exp(-(now - tr.at[i]) / 500);
      texData[k] = c[0]; texData[k + 1] = c[1]; texData[k + 2] = c[2]; texData[k + 3] = 140 + 115 * h;
    }
  }

  function draw(now, dt) {
    if (tr.gen !== gen) { gen = tr.gen; doneAt = tr.state === 'done' ? now - 1e5 : -1; arcs.clear(); conn.clear(); }
    tr.frame(now); tr.drainFresh();
    for (const ev of tr.drainEvents()) {
      if (ev.type === 'steal') arcs.set(ev.conn, { from: ev.from, to: ev.to, t0: now });
      if (ev.type === 'state' && ev.to === 'done') doneAt = ev.from === 'verifying' ? now : now - 1e5;
    }
    clockT += dt;
    tilt += (tiltT - tilt) * Math.min(1, dt * 3);
    const st = tr.state, prog = tr.snap ? tr.progress(now) : 0;
    const ver = tr.verifyFrac();
    const since = doneAt >= 0 ? (now - doneAt) / 1000 : -1;
    const core = since >= 0 ? clamp(since / .7) : 0, boom = since >= 0 ? clamp((since - .55) / 2.4) : 0;
    const fade = st === 'downloading' ? 0 : 1;
    ARM.fill(0); HEAD.fill(0);
    for (const h of tr.heads(now)) {
      let c = conn.get(h.id); if (!c) { c = { dens: 0, peak: 1e6, hit: 0 }; conn.set(h.id, c); }
      c.peak = Math.max(c.peak * .999, h.speed);
      const tgt = h.state === 'active' ? clamp(h.speed / c.peak) : h.state === 'retry' ? .55 : .12;
      c.dens += (tgt - c.dens) * Math.min(1, dt * 3);
      let x = h.cell;
      const a = arcs.get(h.id);
      if (a) {
        const u = clamp((now - a.t0) / (ARC * 1000));
        const d = ((a.to - a.from) % CELLS + CELLS * 1.5) % CELLS - CELLS / 2;
        x = a.from + d * ease(u);
        if (u >= 1 && h.state === 'active') arcs.delete(h.id);
      }
      const i = h.id * 4, ang = cellAng(x);
      ARM[i] = c.dens; ARM[i + 1] = h.state === 'retry' ? 1 : 0; ARM[i + 2] = ang; ARM[i + 3] = 1;
      HEAD[i] = ang; HEAD[i + 1] = h.state === 'active' ? 1 : h.state === 'retry' ? 2 : 3;
      HEAD[i + 2] = h.state === 'connecting' ? .45 + .3 * Math.sin(clockT * 9) : 1;
    }
    fillTex(now);
    gl.bindTexture(gl.TEXTURE_2D, tex);
    gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, CELLS, 1, gl.RGBA, gl.UNSIGNED_BYTE, texData);

    gl.viewport(0, 0, cv.width, cv.height);
    gl.disable(gl.BLEND);
    gl.useProgram(PB.p); gl.bindVertexArray(emptyVAO);
    let u = PB.u;
    gl.uniform2f(u.R, cv.width, cv.height); gl.uniform1f(u.T, clockT); gl.uniform1f(u.S, S); gl.uniform1f(u.TILT, tilt);
    gl.uniform1f(u.PROG, prog); gl.uniform1f(u.VER, ver); gl.uniform1f(u.CORE, core); gl.uniform1f(u.BOOM, boom); gl.uniform1f(u.GLASS, theme.glass ? 1 : 0);
    gl.uniform3fv(u.DIN, col3(theme.diskInRgb)); gl.uniform3fv(u.DOUT, col3(theme.diskOutRgb)); gl.uniform3fv(u.OKC, col3(theme.okRgb));
    gl.uniform1i(u.CEL, 0); gl.uniform4fv(u.HEAD, HEAD); gl.uniform3fv(u.HCOL, HCOL);
    gl.drawArrays(gl.TRIANGLES, 0, 3);

    gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE);
    gl.useProgram(PP.p); gl.bindVertexArray(pVAO);
    u = PP.u;
    gl.uniform2f(u.R, cv.width, cv.height); gl.uniform1f(u.T, clockT); gl.uniform1f(u.S, S); gl.uniform1f(u.TILT, tilt);
    gl.uniform1f(u.PROG, prog); gl.uniform1f(u.BOOM, boom); gl.uniform1f(u.DPR, DPR); gl.uniform1f(u.FADE, fade);
    gl.uniform1f(u.AMBA, reduce ? .35 : 1); gl.uniform1f(u.ARMS, reduce ? .25 : 1);
    gl.uniform3fv(u.DIN, col3(theme.diskInRgb)); gl.uniform3fv(u.DOUT, col3(theme.diskOutRgb));
    gl.uniform4fv(u.ARM, ARM); gl.uniform3fv(u.HCOL, HCOL);
    if (boom < 1) gl.drawArrays(gl.POINTS, MAXC * PER, AMB);
    if (st === 'downloading') gl.drawArrays(gl.POINTS, 0, MAXC * PER);
    gl.bindVertexArray(null);

    center.classList.toggle('hide', core > 0);
    okEl.classList.toggle('on', core > .5);
  }

  function loop(now) {
    if (!alive) return;
    const dt = Math.min(.05, (now - last) / 1000); last = now;
    draw(now, dt);
    raf = requestAnimationFrame(loop);
  }
  const ro = new ResizeObserver(resize); ro.observe(cv);
  resize();
  raf = requestAnimationFrame(loop);

  return {
    ingest(snap) {
      tr.ingest(snap);
      const p = !tr.snap ? null : tr.pct();
      pctI.textContent = p === null ? '—' : Math.floor(p);
      pctD.textContent = p === null ? '' : fracPct(p);
      spdEl.textContent = fmtSpeed(snap && snap.state === 'downloading' ? snap.speed : 0);
    },
    setTheme(t) { theme = t; setColors(); },
    setReduceMotion(b) { reduce = b; },
    destroy() {
      alive = false; cancelAnimationFrame(raf); ro.disconnect(); host.removeEventListener('pointermove', onMove);
      gl.deleteBuffer(buf); gl.deleteTexture(tex); gl.deleteProgram(PB.p); gl.deleteProgram(PP.p);
      gl.getExtension('WEBGL_lose_context')?.loseContext();
      host.innerHTML = '';
    },
  };
}
