(function () {
  "use strict";
  const debugMode = new URLSearchParams(window.location.search).get("debug") === "1";
  const glCanvas = document.getElementById("ease-gl-canvas");
  const canvas = document.getElementById("ease-canvas");
  const ctx = canvas ? canvas.getContext("2d") : null;
  const gl = glCanvas ? glCanvas.getContext("webgl2", { antialias: true, alpha: false, preserveDrawingBuffer: false }) : null;
  const errEl = document.getElementById("ease-error");
  const dbgPanel = document.getElementById("ease-debug-panel");
  const frameStateEl = document.getElementById("ease-frame-state");
  const consoleEl = document.getElementById("ease-console");
  if (debugMode && dbgPanel) dbgPanel.style.display = "block";
  if (!gl && glCanvas) {
    glCanvas.style.display = "none";
    if (canvas) canvas.style.background = "#000";
  }

  const decoder = new TextDecoder("utf-8");
  const encoder = new TextEncoder();
  let wasmMemory = null;
  let wasmExports = null;
  let stopped = false;
  let frameCount = 0;
  let targetFps = 60;
  let lastTickMs = 0;
  const eventQueue = [];
  const heldKeys = new Set();
  let lastMouseX = 0;
  let lastMouseY = 0;
  let mouseDown = 0;
  let audioCtx = null;
  let activeBGM = null;
  let bgmTimer = null;
  let bgmNodes = [];

  // Reusable GPU/2D blit buffers
  let blitRGBA = null;
  let blitW = 0;
  let blitH = 0;
  let blitTex = null;
  let blitProg = null;
  let blitVAO = null;
  let fallbackBlitCanvas = null;
  let fallbackBlitCtx = null;
  let fallbackBlitImg = null;

  // Reusable user GPU textures uploaded via screen:texture
  const userTextures = new Map();
  const userTexImages = new Map();
  let nextUserTexHandle = 0;

  function readStr(ptr, len) {
    if (!wasmMemory || len <= 0) return "";
    return decoder.decode(new Uint8Array(wasmMemory.buffer, ptr >>> 0, len >>> 0));
  }

  function mapKey(k) {
    if (k === "ArrowLeft") return "left";
    if (k === "ArrowRight") return "right";
    if (k === "ArrowUp") return "up";
    if (k === "ArrowDown") return "down";
    if (k === "Escape") return "escape";
    if (k === " ") return "space";
    return k.toLowerCase();
  }

  function ensureAudioCtx() {
    if (audioCtx) return audioCtx;
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx) return null;
    audioCtx = new AudioCtx();
    return audioCtx;
  }

  function unlockAudio() {
    const actx = ensureAudioCtx();
    if (!actx) return;
    if (actx.state === "suspended") {
      actx.resume().then(() => {
        if (activeBGM && !bgmTimer && !stopped) {
          startBGMLoop(activeBGM);
        }
      }).catch(() => {});
    } else if (activeBGM && !bgmTimer && !stopped) {
      startBGMLoop(activeBGM);
    }
  }

  window.addEventListener("keydown", (e) => {
    if (canvas && (e.key === "ArrowLeft" || e.key === "ArrowRight" || e.key === "ArrowUp" || e.key === "ArrowDown" || e.key === " ")) {
      e.preventDefault();
    }
    const mapped = mapKey(e.key);
    if (mapped) heldKeys.add(mapped);
    eventQueue.push({ kind: 2, key: mapped, x: 0, y: 0 });
    unlockAudio();
  });
  window.addEventListener("keyup", (e) => {
    const mapped = mapKey(e.key);
    if (mapped) heldKeys.delete(mapped);
  });
  window.addEventListener("blur", () => {
    heldKeys.clear();
    mouseDown = 0;
  });
  window.addEventListener("pointerdown", unlockAudio);
  window.addEventListener("mouseup", () => {
    mouseDown = 0;
  });
  if (canvas) {
    canvas.addEventListener("mousedown", (e) => {
      unlockAudio();
      const r = canvas.getBoundingClientRect();
      lastMouseX = e.clientX - r.left;
      lastMouseY = e.clientY - r.top;
      mouseDown = 1;
      eventQueue.push({ kind: 3, key: "", x: lastMouseX, y: lastMouseY });
    });
    canvas.addEventListener("mousemove", (e) => {
      const r = canvas.getBoundingClientRect();
      lastMouseX = e.clientX - r.left;
      lastMouseY = e.clientY - r.top;
      eventQueue.push({ kind: 4, key: "", x: lastMouseX, y: lastMouseY });
    });
  }
  window.addEventListener("beforeunload", () => {
    stopBGM();
    eventQueue.push({ kind: 1, key: "", x: 0, y: 0 });
  });

  const COLOR_TABLE = {
    slate: "#1e293b", midnight: "#0f172a", navy: "#0f172a", amber: "#f59e0b",
    emerald: "#10b981", crimson: "#ef4444", red: "#ef4444", blue: "#3b82f6",
    green: "#22c55e", cyan: "#06b6d4", purple: "#a855f7", violet: "#a855f7",
    silver: "#cbd5e1", gray: "#6b7280", grey: "#6b7280", cream: "#fef3c7",
    indigo: "#312e81", gold: "#f59e0b", orange: "#f97316", yellow: "#eab308",
    black: "#000000", white: "#ffffff"
  };

  function resolveColor(c) {
    return COLOR_TABLE[(c || "").toLowerCase()] || c || "#ffffff";
  }

  function resolveColorRGB(c) {
    const hex = resolveColor(c);
    if (hex[0] === "#") {
      if (hex.length === 4) {
        const r = parseInt(hex[1] + hex[1], 16) || 0;
        const g = parseInt(hex[2] + hex[2], 16) || 0;
        const b = parseInt(hex[3] + hex[3], 16) || 0;
        return [r / 255, g / 255, b / 255];
      }
      if (hex.length >= 7) {
        const r = parseInt(hex.slice(1, 3), 16) || 0;
        const g = parseInt(hex.slice(3, 5), 16) || 0;
        const b = parseInt(hex.slice(5, 7), 16) || 0;
        return [r / 255, g / 255, b / 255];
      }
    }
    return [1, 1, 1];
  }

  function unpackBlitRGB(vals, outRGBA) {
    const n = vals.length;
    for (let i = 0; i < n; i++) {
      const fv = vals[i];
      const rgb = Number.isNaN(fv) ? 0 : (fv | 0);
      const pi = i * 4;
      outRGBA[pi] = (rgb >> 16) & 0xff;
      outRGBA[pi + 1] = (rgb >> 8) & 0xff;
      outRGBA[pi + 2] = rgb & 0xff;
      outRGBA[pi + 3] = 255;
    }
  }

  function rotEulerJS(p, r) {
    const cx = Math.cos(r[0]), sx = Math.sin(r[0]), cy = Math.cos(r[1]), sy = Math.sin(r[1]), cz = Math.cos(r[2]), sz = Math.sin(r[2]);
    const ax = p[0]*cz - p[1]*sz, ay = p[0]*sz + p[1]*cz, az = p[2];
    const bx = ax, by = ay*cx - az*sx, bz = ay*sx + az*cx;
    return [bx*cy + bz*sy, by, -bx*sy + bz*cy];
  }
  function eulerToMat3JS(r) {
    const cx = Math.cos(r[0]), sx = Math.sin(r[0]), cy = Math.cos(r[1]), sy = Math.sin(r[1]), cz = Math.cos(r[2]), sz = Math.sin(r[2]);
    return [cy*cz + sy*sx*sz, -cy*sz + sy*sx*cz, sy*cx, cx*sz, cx*cz, -sx, -sy*cz + cy*sx*sz, sy*sz + cy*sx*cz, cy*cx];
  }
  function composeEulerJS(pr, cr) {
    if (pr[0]===0 && pr[1]===0 && pr[2]===0) return cr;
    if (cr[0]===0 && cr[1]===0 && cr[2]===0) return pr;
    const a = eulerToMat3JS(pr), b = eulerToMat3JS(cr), m = new Array(9);
    for (let r = 0; r < 3; r++) for (let c = 0; c < 3; c++) m[r*3+c] = a[r*3]*b[c] + a[r*3+1]*b[3+c] + a[r*3+2]*b[6+c];
    const rx = Math.asin(Math.max(-1, Math.min(1, -m[5])));
    if (Math.abs(Math.cos(rx)) > 1e-6) return [rx, Math.atan2(m[2], m[8]), Math.atan2(m[3], m[4])];
    return [rx, Math.atan2(-m[6], m[0]), 0];
  }
  function composeXformJS(p, c) {
    const rp = rotEulerJS([c.pos[0]*p.scale[0], c.pos[1]*p.scale[1], c.pos[2]*p.scale[2]], p.rot);
    return { pos: [p.pos[0]+rp[0], p.pos[1]+rp[1], p.pos[2]+rp[2]], rot: composeEulerJS(p.rot, c.rot), scale: [c.scale[0]*p.scale[0], c.scale[1]*p.scale[1], c.scale[2]*p.scale[2]] };
  }
  const blended = (p) => p.alphaMode === 3 || (p.alphaMode === 0 && p.opacity < 0.999);
  function readPropEntryJS(dv, st, readStrFn) {
    if (st.off + 196 > dv.byteLength) return null;
    const o = st.off;
    const profLen = dv.getUint32(o + 116, true);
    const holeCount = dv.getUint32(o + 120, true);
    const meshDeform = [dv.getFloat32(o + 148, true), dv.getFloat32(o + 152, true), dv.getFloat32(o + 156, true), dv.getFloat32(o + 160, true), dv.getFloat32(o + 164, true)];
    st.off = o + 196;
    if (st.off + profLen * 8 > dv.byteLength) return null;
    const profile = [];
    for (let i = 0; i < profLen; i++) {
      profile.push([dv.getFloat32(st.off, true), dv.getFloat32(st.off + 4, true)]);
      st.off += 8;
    }
    const holes = [];
    for (let hi = 0; hi < holeCount; hi++) {
      if (st.off + 4 > dv.byteLength) return null;
      const ringLen = dv.getUint32(st.off, true);
      st.off += 4;
      if (st.off + ringLen * 8 > dv.byteLength) return null;
      const ring = [];
      for (let i = 0; i < ringLen; i++) {
        ring.push([dv.getFloat32(st.off, true), dv.getFloat32(st.off + 4, true)]);
        st.off += 8;
      }
      if (ring.length > 0) holes.push(ring);
    }
    return {
      meshKind: dv.getUint8(o),
      meshSize: [dv.getFloat32(o + 4, true), dv.getFloat32(o + 8, true), dv.getFloat32(o + 12, true)],
      pos: [dv.getFloat32(o + 16, true), dv.getFloat32(o + 20, true), dv.getFloat32(o + 24, true)],
      rot: [dv.getFloat32(o + 28, true), dv.getFloat32(o + 32, true), dv.getFloat32(o + 36, true)],
      scale: [dv.getFloat32(o + 40, true), dv.getFloat32(o + 44, true), dv.getFloat32(o + 48, true)],
      color: readStrFn(dv.getUint32(o + 52, true), dv.getUint32(o + 56, true)),
      emissive: readStrFn(dv.getUint32(o + 60, true), dv.getUint32(o + 64, true)),
      roughness: dv.getFloat32(o + 68, true),
      metalness: dv.getFloat32(o + 72, true),
      glow: dv.getFloat32(o + 76, true),
      opacity: dv.getFloat32(o + 80, true),
      pattern: dv.getUint8(o + 84),
      blend: dv.getUint8(o + 85),
      texture: dv.getUint32(o + 88, true),
      roughnessMap: dv.getUint32(o + 124, true),
      metalnessMap: dv.getUint32(o + 128, true),
      normalMap: dv.getUint32(o + 132, true),
      emissiveMap: dv.getUint32(o + 144, true),
      doubleSided: dv.getUint8(o + 2),
      alphaMode: dv.getUint8(o + 3),
      detailNormalMap: dv.getUint32(o + 168, true),
      detailRoughnessMap: dv.getUint32(o + 172, true),
      detailScale: dv.getFloat32(o + 176, true),
      heightMap: dv.getUint32(o + 180, true),
      parallaxDepth: dv.getFloat32(o + 184, true),
      shader: readStrFn(dv.getUint32(o + 188, true), dv.getUint32(o + 192, true)),
      uvScale: [dv.getFloat32(o + 136, true), dv.getFloat32(o + 140, true)],
      meshRadius: dv.getFloat32(o + 108, true),
      meshSegments: dv.getInt32(o + 112, true),
      meshProfile: profile,
      meshHoles: holes,
      meshDeform,
    };
  }
  function decodeGroupsJS(dv, st, count, parent, readStrFn, out) {
    for (let i = 0; i < count; i++) {
      if (st.off + 52 > dv.byteLength) return false;
      const o = st.off;
      const gx = composeXformJS(parent, {
        pos: [dv.getFloat32(o, true), dv.getFloat32(o + 4, true), dv.getFloat32(o + 8, true)],
        rot: [dv.getFloat32(o + 12, true), dv.getFloat32(o + 16, true), dv.getFloat32(o + 20, true)],
        scale: [dv.getFloat32(o + 24, true), dv.getFloat32(o + 28, true), dv.getFloat32(o + 32, true)],
      });
      const propCnt = dv.getUint32(o + 36, true), subCnt = dv.getUint32(o + 40, true);
      st.off = o + 52;
      for (let j = 0; j < propCnt; j++) {
        const p = readPropEntryJS(dv, st, readStrFn);
        if (!p) return false;
        if (p.meshKind > 0) {
          const px = composeXformJS(gx, { pos: p.pos, rot: p.rot, scale: p.scale });
          p.pos = px.pos; p.rot = px.rot; p.scale = px.scale;
          out.push(p);
        }
      }
      if (!decodeGroupsJS(dv, st, subCnt, gx, readStrFn, out)) return false;
    }
    return true;
  }
  function decodeRenderWorld(dv, readStrFn) {
    if (dv.byteLength < 104) return null;
    const cam = {
      x: dv.getFloat32(0, true), y: dv.getFloat32(4, true), z: dv.getFloat32(8, true),
      yaw: dv.getFloat32(12, true), pitch: dv.getFloat32(16, true),
      roll: dv.getFloat32(20, true), fov: dv.getFloat32(24, true),
    };
    const sun = {
      dir: [dv.getFloat32(28, true), dv.getFloat32(32, true), dv.getFloat32(36, true)],
      color: readStrFn(dv.getUint32(40, true), dv.getUint32(44, true)),
      intensity: dv.getFloat32(48, true),
      shadows: dv.getUint8(52),
    };
    const env = {
      sky: readStrFn(dv.getUint32(56, true), dv.getUint32(60, true)),
      horizon: readStrFn(dv.getUint32(64, true), dv.getUint32(68, true)),
      ambient: dv.getFloat32(72, true),
      fog: dv.getFloat32(76, true),
      bloom: dv.getFloat32(80, true),
      exposure: dv.getFloat32(84, true),
      tonemap: dv.getUint8(88),
    };
    const propCount = dv.getUint32(92, true);
    const groupCount = dv.getUint32(96, true);
    const lightCount = dv.getUint32(100, true);
    const st = { off: 104 };
    const props = [];
    for (let i = 0; i < propCount; i++) {
      const p = readPropEntryJS(dv, st, readStrFn);
      if (!p) return null;
      if (p.meshKind > 0) props.push(p);
    }
    if (!decodeGroupsJS(dv, st, groupCount, { pos: [0,0,0], rot: [0,0,0], scale: [1,1,1] }, readStrFn, props)) return null;
    if (st.off + lightCount * 24 > dv.byteLength) return null;
    let off = st.off;
    const lights = new Array(lightCount);
    for (let i = 0; i < lightCount; i++) {
      lights[i] = {
        pos: [dv.getFloat32(off, true), dv.getFloat32(off + 4, true), dv.getFloat32(off + 8, true)],
        intensity: dv.getFloat32(off + 12, true),
        color: readStrFn(dv.getUint32(off + 16, true), dv.getUint32(off + 20, true)),
      };
      off += 24;
    }
    return { cam, sun, env, props, lights };
  }

  let worldProg = null, worldU = null, worldPrims = [null, null, null, null, null, null], dynWorldPrims = new Map(), warnedNoWebGLWorld = false;
  function pushPNU(a, px, py, pz, nx, ny, nz, u, v) { a.push(px, py, pz, nx, ny, nz, u, v); }
  function pushQuadPNU(a, p0, p1, p2, p3, n) {
    pushPNU(a, p0[0], p0[1], p0[2], n[0], n[1], n[2], 0, 0);
    pushPNU(a, p1[0], p1[1], p1[2], n[0], n[1], n[2], 1, 0);
    pushPNU(a, p2[0], p2[1], p2[2], n[0], n[1], n[2], 1, 1);
    pushPNU(a, p0[0], p0[1], p0[2], n[0], n[1], n[2], 0, 0);
    pushPNU(a, p2[0], p2[1], p2[2], n[0], n[1], n[2], 1, 1);
    pushPNU(a, p3[0], p3[1], p3[2], n[0], n[1], n[2], 0, 1);
  }
  function buildUnitTorusJS(radialSegs, tubularSegs) {
    const v = [];
    for (let i = 0; i < radialSegs; i++) {
      const u0 = i / radialSegs, u1 = (i + 1) / radialSegs;
      const cu0 = Math.cos(u0 * 2 * Math.PI), su0 = Math.sin(u0 * 2 * Math.PI);
      const cu1 = Math.cos(u1 * 2 * Math.PI), su1 = Math.sin(u1 * 2 * Math.PI);
      for (let j = 0; j < tubularSegs; j++) {
        const t0 = j / tubularSegs, t1 = (j + 1) / tubularSegs;
        const cv0 = Math.cos(t0 * 2 * Math.PI), sv0 = Math.sin(t0 * 2 * Math.PI);
        const cv1 = Math.cos(t1 * 2 * Math.PI), sv1 = Math.sin(t1 * 2 * Math.PI);
        pushPNU(v, cu0, 0, su0, cu0 * cv0, sv0, su0 * cv0, u0, t0);
        pushPNU(v, cu1, 0, su1, cu1 * cv1, sv1, su1 * cv1, u1, t1);
        pushPNU(v, cu1, 0, su1, cu1 * cv0, sv0, su1 * cv0, u1, t0);
        pushPNU(v, cu0, 0, su0, cu0 * cv0, sv0, su0 * cv0, u0, t0);
        pushPNU(v, cu0, 0, su0, cu0 * cv1, sv1, su0 * cv1, u0, t1);
        pushPNU(v, cu1, 0, su1, cu1 * cv1, sv1, su1 * cv1, u1, t1);
      }
    }
    return new Float32Array(v);
  }
  function norm3JS(x, y, z) { const l = Math.hypot(x, y, z); return l > 1e-12 ? [x/l, y/l, z/l] : [0, 1, 0]; }
  function pushTriOrientedJS(a, p0, p1, p2, n) {
    const e1 = [p1[0]-p0[0], p1[1]-p0[1], p1[2]-p0[2]], e2 = [p2[0]-p0[0], p2[1]-p0[1], p2[2]-p0[2]];
    const cx = e1[1]*e2[2] - e1[2]*e2[1], cy = e1[2]*e2[0] - e1[0]*e2[2], cz = e1[0]*e2[1] - e1[1]*e2[0];
    if (cx*n[0] + cy*n[1] + cz*n[2] < 0) { const t = p1; p1 = p2; p2 = t; }
    pushPNU(a, p0[0], p0[1], p0[2], n[0], n[1], n[2], 0, 0);
    pushPNU(a, p1[0], p1[1], p1[2], n[0], n[1], n[2], 1, 0);
    pushPNU(a, p2[0], p2[1], p2[2], n[0], n[1], n[2], 0.5, 1);
  }
  function pushQuadOrientedJS(a, p0, p1, p2, p3, n) { pushTriOrientedJS(a, p0, p1, p2, n); pushTriOrientedJS(a, p0, p2, p3, n); }
  function pushTriOrientedUVJS(a, p0, p1, p2, uv0, uv1, uv2, n) {
    const e1 = [p1[0]-p0[0], p1[1]-p0[1], p1[2]-p0[2]], e2 = [p2[0]-p0[0], p2[1]-p0[1], p2[2]-p0[2]];
    const cx = e1[1]*e2[2] - e1[2]*e2[1], cy = e1[2]*e2[0] - e1[0]*e2[2], cz = e1[0]*e2[1] - e1[1]*e2[0];
    if (cx*n[0] + cy*n[1] + cz*n[2] < 0) { const t = p1; p1 = p2; p2 = t; const tu = uv1; uv1 = uv2; uv2 = tu; }
    pushPNU(a, p0[0], p0[1], p0[2], n[0], n[1], n[2], uv0[0], uv0[1]);
    pushPNU(a, p1[0], p1[1], p1[2], n[0], n[1], n[2], uv1[0], uv1[1]);
    pushPNU(a, p2[0], p2[1], p2[2], n[0], n[1], n[2], uv2[0], uv2[1]);
  }
  function pushQuadOrientedUVJS(a, p0, p1, p2, p3, uvs, n) {
    pushTriOrientedUVJS(a, p0, p1, p2, uvs[0], uvs[1], uvs[2], n);
    pushTriOrientedUVJS(a, p0, p2, p3, uvs[0], uvs[2], uvs[3], n);
  }
  function buildBevelVertsJS(w, h, d, radius) {
    w = Math.max(0.001, w); h = Math.max(0.001, h); d = Math.max(0.001, d);
    const v = [];
    if (radius <= 1e-6) {
      const hx = w*0.5, hy = h*0.5, hz = d*0.5;
      pushQuadOrientedJS(v, [-hx,-hy,hz],[hx,-hy,hz],[hx,hy,hz],[-hx,hy,hz],[0,0,1]);
      pushQuadOrientedJS(v, [hx,-hy,-hz],[-hx,-hy,-hz],[-hx,hy,-hz],[hx,hy,-hz],[0,0,-1]);
      pushQuadOrientedJS(v, [hx,-hy,hz],[hx,-hy,-hz],[hx,hy,-hz],[hx,hy,hz],[1,0,0]);
      pushQuadOrientedJS(v, [-hx,-hy,-hz],[-hx,-hy,hz],[-hx,hy,hz],[-hx,hy,-hz],[-1,0,0]);
      pushQuadOrientedJS(v, [-hx,hy,hz],[hx,hy,hz],[hx,hy,-hz],[-hx,hy,-hz],[0,1,0]);
      pushQuadOrientedJS(v, [-hx,-hy,-hz],[hx,-hy,-hz],[hx,-hy,hz],[-hx,-hy,hz],[0,-1,0]);
      return new Float32Array(v);
    }
    const r = Math.min(radius, 0.499 * Math.min(w, h, d));
    const hx = w*0.5, hy = h*0.5, hz = d*0.5, ix = hx-r, iy = hy-r, iz = hz-r;
    const sw = w - 2*r, sh = h - 2*r, sd = d - 2*r, sc = r * Math.SQRT2;
    const uvFront = [[0,0],[sw,0],[sw,sh],[0,sh]];
    const uvSide = [[0,0],[sd,0],[sd,sh],[0,sh]];
    const uvTop = [[0,0],[sw,0],[sw,sd],[0,sd]];
    pushQuadOrientedUVJS(v, [-ix,-iy,hz],[ix,-iy,hz],[ix,iy,hz],[-ix,iy,hz], uvFront, [0,0,1]);
    pushQuadOrientedUVJS(v, [ix,-iy,-hz],[-ix,-iy,-hz],[-ix,iy,-hz],[ix,iy,-hz], uvFront, [0,0,-1]);
    pushQuadOrientedUVJS(v, [hx,-iy,iz],[hx,-iy,-iz],[hx,iy,-iz],[hx,iy,iz], uvSide, [1,0,0]);
    pushQuadOrientedUVJS(v, [-hx,-iy,-iz],[-hx,-iy,iz],[-hx,iy,iz],[-hx,iy,-iz], uvSide, [-1,0,0]);
    pushQuadOrientedUVJS(v, [-ix,hy,iz],[ix,hy,iz],[ix,hy,-iz],[-ix,hy,-iz], uvTop, [0,1,0]);
    pushQuadOrientedUVJS(v, [-ix,-hy,-iz],[ix,-hy,-iz],[ix,-hy,iz],[-ix,-hy,iz], uvTop, [0,-1,0]);
    const uvChZ = [[0,0],[sd,0],[sd,sc],[0,sc]];
    const uvChY = [[0,0],[sh,0],[sh,sc],[0,sc]];
    const uvChX = [[0,0],[sw,0],[sw,sc],[0,sc]];
    for (const sx of [-1, 1]) {
      for (const sy of [-1, 1]) pushQuadOrientedUVJS(v, [sx*hx,sy*iy,-iz],[sx*hx,sy*iy,iz],[sx*ix,sy*hy,iz],[sx*ix,sy*hy,-iz], uvChZ, norm3JS(sx,sy,0));
      for (const sz of [-1, 1]) pushQuadOrientedUVJS(v, [sx*hx,-iy,sz*iz],[sx*hx,iy,sz*iz],[sx*ix,iy,sz*hz],[sx*ix,-iy,sz*hz], uvChY, norm3JS(sx,0,sz));
    }
    for (const sy of [-1, 1]) for (const sz of [-1, 1]) pushQuadOrientedUVJS(v, [-ix,sy*hy,sz*iz],[ix,sy*hy,sz*iz],[ix,sy*iy,sz*hz],[-ix,sy*iy,sz*hz], uvChX, norm3JS(0,sy,sz));
    for (const sx of [-1, 1]) for (const sy of [-1, 1]) for (const sz of [-1, 1]) pushTriOrientedUVJS(v, [sx*hx,sy*iy,sz*iz],[sx*ix,sy*hy,sz*iz],[sx*ix,sy*iy,sz*hz], [0,0],[sc,0],[0.5*sc,sc], norm3JS(sx,sy,sz));
    return new Float32Array(v);
  }
  function buildLatheVertsJS(profile, segs) {
    if (!profile || profile.length < 2) return buildBevelVertsJS(0.1, 0.1, 0.1, 0);
    segs = Math.max(3, Math.min(128, segs > 0 ? segs : 24));
    let pts = profile.map(p => [Math.max(0, p[0]), p[1]]);
    if (pts[0][1] > pts[pts.length - 1][1]) pts.reverse();
    const arc = [0];
    for (let i = 1; i < pts.length; i++) arc.push(arc[i-1] + Math.hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1]));
    const tot = arc[arc.length - 1];
    const vc = pts.map((_, i) => tot > 1e-9 ? arc[i]/tot : i/(pts.length-1));
    const norms = pts.map((_, i) => {
      let nr = 0, ny = 0;
      if (i > 0) { const dr = pts[i][0]-pts[i-1][0], dy = pts[i][1]-pts[i-1][1], l = Math.hypot(dr, dy); if (l > 1e-9) { nr += dy/l; ny -= dr/l; } }
      if (i + 1 < pts.length) { const dr = pts[i+1][0]-pts[i][0], dy = pts[i+1][1]-pts[i][1], l = Math.hypot(dr, dy); if (l > 1e-9) { nr += dy/l; ny -= dr/l; } }
      const l = Math.hypot(nr, ny);
      return l > 1e-9 ? [nr/l, ny/l] : [0, i === 0 ? -1 : 1];
    });
    if (pts[0][0] <= 1e-6) norms[0] = [0, -1];
    if (pts[pts.length - 1][0] <= 1e-6) norms[pts.length - 1] = [0, 1];
    const ring = [];
    for (let i = 0; i < pts.length; i++) {
      const [r, y] = pts[i], [nr, ny] = norms[i];
      for (let j = 0; j <= segs; j++) {
        const u = j / segs, th = u * 2 * Math.PI, ct = Math.cos(th), st = Math.sin(th);
        const n = r <= 1e-6 ? [0, ny, 0] : norm3JS(nr*ct, ny, -nr*st);
        ring.push([r*ct, y, -r*st, n[0], n[1], n[2], u, vc[i]]);
      }
    }
    const v = [], cols = segs + 1;
    const emitV = (vt) => pushPNU(v, vt[0], vt[1], vt[2], vt[3], vt[4], vt[5], vt[6], vt[7]);
    for (let i = 0; i < pts.length - 1; i++) {
      for (let j = 0; j < segs; j++) {
        const a = ring[i*cols+j], b = ring[i*cols+j+1], c = ring[(i+1)*cols+j], d = ring[(i+1)*cols+j+1];
        emitV(a); emitV(b); emitV(d); emitV(a); emitV(d); emitV(c);
      }
    }
    const addCap = (pt, ny) => {
      if (pt[0] <= 1e-6) return;
      for (let j = 0; j < segs; j++) {
        const th0 = (j/segs)*2*Math.PI, th1 = ((j+1)/segs)*2*Math.PI;
        const p0 = [0, pt[1], 0], p1 = [pt[0]*Math.cos(th0), pt[1], -pt[0]*Math.sin(th0)], p2 = [pt[0]*Math.cos(th1), pt[1], -pt[0]*Math.sin(th1)];
        const a = ny > 0 ? p1 : p2, b = ny > 0 ? p2 : p1;
        pushPNU(v, p0[0], p0[1], p0[2], 0, ny, 0, 0.5, 0.5);
        pushPNU(v, a[0], a[1], a[2], 0, ny, 0, 0.5, 0.5);
        pushPNU(v, b[0], b[1], b[2], 0, ny, 0, 0.5, 0.5);
      }
    };
    addCap(pts[0], -1); addCap(pts[pts.length - 1], 1);
    return new Float32Array(v);
  }
  function triangulate2DJS(outline) {
    const clean = (pts) => {
      const out = [];
      for (const p of pts) {
        if (out.length === 0 || Math.abs(p[0]-out[out.length-1][0]) >= 1e-7 || Math.abs(p[1]-out[out.length-1][1]) >= 1e-7) out.push([p[0], p[1]]);
      }
      if (out.length > 1 && Math.abs(out[0][0]-out[out.length-1][0]) < 1e-7 && Math.abs(out[0][1]-out[out.length-1][1]) < 1e-7) out.pop();
      return out;
    };
    const orient = (pts) => {
      let sum = 0;
      for (let i = 0; i < pts.length; i++) { const j = (i + 1) % pts.length; sum += pts[i][0]*pts[j][1] - pts[j][0]*pts[i][1]; }
      const cp = pts.slice();
      if (sum < 0) cp.reverse();
      return cp;
    };
    const cross2 = (a, b, c) => (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]);
    const ptInTri = (p, a, b, c) => {
      if ((Math.abs(p[0]-a[0])<1e-8 && Math.abs(p[1]-a[1])<1e-8) || (Math.abs(p[0]-b[0])<1e-8 && Math.abs(p[1]-b[1])<1e-8) || (Math.abs(p[0]-c[0])<1e-8 && Math.abs(p[1]-c[1])<1e-8)) return false;
      return cross2(a, b, p) >= -1e-9 && cross2(b, c, p) >= -1e-9 && cross2(c, a, p) >= -1e-9;
    };
    const outer0 = clean(outline || []);
    if (outer0.length < 3) return { poly: outer0, tris: [] };
    const poly = orient(outer0);
    const idx = poly.map((_, i) => i), tris = [];
    let guard = poly.length * poly.length;
    while (idx.length > 3 && guard-- > 0) {
      let cut = -1;
      for (let pos = 0; pos < idx.length; pos++) {
        const n = idx.length, ip = idx[(pos+n-1)%n], ic = idx[pos], ix = idx[(pos+1)%n];
        if (cross2(poly[ip], poly[ic], poly[ix]) <= 1e-10) continue;
        let ok = true;
        for (let k = 0; k < n; k++) { const ik = idx[k]; if (ik !== ip && ik !== ic && ik !== ix && ptInTri(poly[ik], poly[ip], poly[ic], poly[ix])) { ok = false; break; } }
        if (ok) { cut = pos; break; }
      }
      if (cut < 0) break;
      const m = idx.length;
      tris.push([idx[(cut+m-1)%m], idx[cut], idx[(cut+1)%m]]);
      idx.splice(cut, 1);
    }
    if (idx.length === 3 && cross2(poly[idx[0]], poly[idx[1]], poly[idx[2]]) > 1e-10) tris.push([idx[0], idx[1], idx[2]]);
    return { poly, tris };
  }
  function buildExtrudeVertsJS(outline, holes, depth) {
    const cleanRing = (pts) => {
      const out = [];
      for (const p of pts) {
        if (out.length === 0 || Math.abs(p[0]-out[out.length-1][0]) >= 1e-7 || Math.abs(p[1]-out[out.length-1][1]) >= 1e-7) out.push([p[0], p[1]]);
      }
      if (out.length > 1 && Math.abs(out[0][0]-out[out.length-1][0]) < 1e-7 && Math.abs(out[0][1]-out[out.length-1][1]) < 1e-7) out.pop();
      return out;
    };
    const orientRing = (pts, ccw) => {
      let sum = 0;
      for (let i = 0; i < pts.length; i++) { const j = (i + 1) % pts.length; sum += pts[i][0]*pts[j][1] - pts[j][0]*pts[i][1]; }
      const cp = pts.slice();
      if ((ccw && sum < 0) || (!ccw && sum > 0)) cp.reverse();
      return cp;
    };
    const cross2 = (a, b, c) => (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]);
    const ptInTri = (p, a, b, c) => {
      if ((Math.abs(p[0]-a[0])<1e-8 && Math.abs(p[1]-a[1])<1e-8) || (Math.abs(p[0]-b[0])<1e-8 && Math.abs(p[1]-b[1])<1e-8) || (Math.abs(p[0]-c[0])<1e-8 && Math.abs(p[1]-c[1])<1e-8)) return false;
      return cross2(a, b, p) >= -1e-9 && cross2(b, c, p) >= -1e-9 && cross2(c, a, p) >= -1e-9;
    };
    const rmIdx = (h) => { let b = 0; for (let i = 1; i < h.length; i++) if (h[i][0] > h[b][0] || (h[i][0] === h[b][0] && h[i][1] > h[b][1])) b = i; return b; };
    const outer0 = cleanRing(outline || []);
    if (outer0.length < 3) return buildUnitBoxJS();
    const outer = orientRing(outer0, true);
    const chs = (holes || []).map(cleanRing).filter(h => h.length >= 3).map(h => orientRing(h, false));
    chs.sort((a, b) => { const ha = a[rmIdx(a)], hb = b[rmIdx(b)]; return hb[0] !== ha[0] ? hb[0] - ha[0] : hb[1] - ha[1]; });
    const samePt = (a, b) => Math.abs(a[0] - b[0]) < 1e-9 && Math.abs(a[1] - b[1]) < 1e-9;
    const segCross = (a, b, c, d) => {
      if (samePt(a, c) || samePt(a, d) || samePt(b, c) || samePt(b, d)) return false;
      const o1 = cross2(a, b, c), o2 = cross2(a, b, d), o3 = cross2(c, d, a), o4 = cross2(c, d, b);
      return ((o1 > 1e-10 && o2 < -1e-10) || (o1 < -1e-10 && o2 > 1e-10)) && ((o3 > 1e-10 && o4 < -1e-10) || (o3 < -1e-10 && o4 > 1e-10));
    };
    const bridgeClear = (m, pIdx) => {
      const t = poly[pIdx];
      for (let i = 0; i < poly.length; i++) if (segCross(m, t, poly[i], poly[(i + 1) % poly.length])) return false;
      return true;
    };
    let poly = outer.slice();
    for (const h of chs) {
      const mIdx = rmIdx(h), m = h[mIdx];
      let bestX = Infinity, bestP = 0, bestI = m, found = false;
      for (let i = 0; i < poly.length; i++) {
        const a = poly[i], b = poly[(i + 1) % poly.length];
        if (!(a[1] <= m[1] && b[1] > m[1]) || Math.abs(a[1] - b[1]) < 1e-12) continue;
        const ix = a[0] + ((m[1] - a[1]) / (b[1] - a[1])) * (b[0] - a[0]);
        if (ix >= m[0] - 1e-9 && ix < bestX) { bestX = ix; bestI = [ix, m[1]]; bestP = a[0] >= b[0] ? i : (i + 1) % poly.length; found = true; }
      }
      if (!found) {
        let bestD = Infinity;
        for (let i = 0; i < poly.length; i++) { const d = (poly[i][0]-m[0])**2 + (poly[i][1]-m[1])**2; if (d < bestD) { bestD = d; bestP = i; } }
      } else {
        const pc = poly[bestP], ccw = cross2(m, bestI, pc) >= 0;
        let bestCos = -2, bestDist = Infinity, chosen = bestP;
        for (let i = 0; i < poly.length; i++) {
          if (i === bestP || poly[i][0] < m[0] - 1e-9) continue;
          const prev = poly[(i + poly.length - 1) % poly.length], next = poly[(i + 1) % poly.length];
          if (cross2(prev, poly[i], next) >= -1e-10) continue;
          if (!(ccw ? ptInTri(poly[i], m, bestI, pc) : ptInTri(poly[i], m, pc, bestI))) continue;
          const dx = poly[i][0] - m[0], dy = poly[i][1] - m[1], d = Math.hypot(dx, dy);
          if (d < 1e-9) continue;
          const c = dx / d;
          if (c > bestCos + 1e-9 || (Math.abs(c - bestCos) <= 1e-9 && d < bestDist)) { bestCos = c; bestDist = d; chosen = i; }
        }
        if (!bridgeClear(m, chosen)) {
          let bestD = Infinity;
          for (let i = 0; i < poly.length; i++) {
            if (!bridgeClear(m, i)) continue;
            const d = (poly[i][0]-m[0])**2 + (poly[i][1]-m[1])**2;
            if (d < bestD) { bestD = d; chosen = i; }
          }
        }
        bestP = chosen;
      }
      const next = poly.slice(0, bestP + 1);
      for (let k = 0; k < h.length; k++) next.push(h[(mIdx + k) % h.length]);
      next.push(h[mIdx]);
      poly = next.concat(poly.slice(bestP));
    }
    const idx = poly.map((_, i) => i), tris = [];
    let guard = poly.length * poly.length;
    while (idx.length > 3 && guard-- > 0) {
      let cut = -1;
      for (let pos = 0; pos < idx.length; pos++) {
        const n = idx.length, ip = idx[(pos+n-1)%n], ic = idx[pos], ix = idx[(pos+1)%n];
        if (cross2(poly[ip], poly[ic], poly[ix]) <= 1e-10) continue;
        let ok = true;
        for (let k = 0; k < n; k++) { const ik = idx[k]; if (ik !== ip && ik !== ic && ik !== ix && ptInTri(poly[ik], poly[ip], poly[ic], poly[ix])) { ok = false; break; } }
        if (ok) { cut = pos; break; }
      }
      if (cut < 0) break;
      const m = idx.length;
      tris.push([idx[(cut+m-1)%m], idx[cut], idx[(cut+1)%m]]);
      idx.splice(cut, 1);
    }
    if (idx.length === 3 && cross2(poly[idx[0]], poly[idx[1]], poly[idx[2]]) > 1e-10) tris.push([idx[0], idx[1], idx[2]]);
    if (tris.length === 0) return buildUnitBoxJS();
    const hz = Math.max(0.001, depth) * 0.5;
    let minX = outer[0][0], maxX = outer[0][0], minY = outer[0][1];
    for (const p of outer) { if (p[0]<minX) minX=p[0]; if (p[0]>maxX) maxX=p[0]; if (p[1]<minY) minY=p[1]; }
    const v = [];
    for (const t of tris) {
      const a = poly[t[0]], b = poly[t[1]], c = poly[t[2]];
      const ua = a[0]-minX, va = a[1]-minY, ub = b[0]-minX, vb = b[1]-minY, uc = c[0]-minX, vc = c[1]-minY;
      pushPNU(v, a[0], a[1], hz, 0, 0, 1, ua, va); pushPNU(v, b[0], b[1], hz, 0, 0, 1, ub, vb); pushPNU(v, c[0], c[1], hz, 0, 0, 1, uc, vc);
      pushPNU(v, a[0], a[1], -hz, 0, 0, -1, maxX-a[0], va); pushPNU(v, c[0], c[1], -hz, 0, 0, -1, maxX-c[0], vc); pushPNU(v, b[0], b[1], -hz, 0, 0, -1, maxX-b[0], vb);
    }
    const pushWalls = (ring) => {
      const n = ring.length;
      const edgeN = new Array(n);
      for (let i = 0; i < n; i++) {
        const p0 = ring[i], p1 = ring[(i + 1) % n], dx = p1[0] - p0[0], dy = p1[1] - p0[1], len = Math.hypot(dx, dy);
        edgeN[i] = len >= 1e-9 ? [dy / len, -dx / len] : null;
      }
      const smoothN = (a, b) => {
        const na = edgeN[a], nb = edgeN[b];
        if (a !== b && nb && na[0]*nb[0] + na[1]*nb[1] > 0.75) {
          const sx = na[0] + nb[0], sy = na[1] + nb[1], l = Math.hypot(sx, sy);
          if (l > 1e-9) return [sx / l, sy / l];
        }
        return na;
      };
      let arc = 0;
      const v0 = 0, v1 = Math.max(0.001, depth);
      for (let i = 0; i < n; i++) {
        if (!edgeN[i]) continue;
        const p0 = ring[i], p1 = ring[(i + 1) % n], len = Math.hypot(p1[0] - p0[0], p1[1] - p0[1]);
        const n0 = smoothN(i, (i + n - 1) % n), n1 = smoothN(i, (i + 1) % n);
        const u0 = arc, u1 = arc + len;
        arc += len;
        pushPNU(v, p0[0], p0[1], hz, n0[0], n0[1], 0, u0, v0);
        pushPNU(v, p0[0], p0[1], -hz, n0[0], n0[1], 0, u0, v1);
        pushPNU(v, p1[0], p1[1], -hz, n1[0], n1[1], 0, u1, v1);
        pushPNU(v, p0[0], p0[1], hz, n0[0], n0[1], 0, u0, v0);
        pushPNU(v, p1[0], p1[1], -hz, n1[0], n1[1], 0, u1, v1);
        pushPNU(v, p1[0], p1[1], hz, n1[0], n1[1], 0, u1, v0);
      }
    };
    pushWalls(outer);
    for (const h of chs) pushWalls(h);
    return new Float32Array(v);
  }
  function buildSweepVertsJS(packed, segs) {
    const n = Math.floor((packed ? packed.length : 0) / 2);
    if (n < 2) return buildUnitBoxJS();
    segs = Math.max(3, Math.min(64, segs > 0 ? segs : 12));
    const pts = [], rad = [], arc = [0];
    for (let i = 0; i < n; i++) {
      pts.push([packed[i*2][0], packed[i*2][1], packed[i*2+1][0]]);
      rad.push(Math.max(0, packed[i*2+1][1]));
      if (i > 0) arc.push(arc[i-1] + Math.hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1], pts[i][2]-pts[i-1][2]));
    }
    const tot = arc[n-1];
    const T = [];
    for (let i = 0; i < n; i++) {
      const a = i === 0 ? pts[0] : (i === n-1 ? pts[n-2] : pts[i-1]);
      const b = i === 0 ? pts[1] : (i === n-1 ? pts[n-1] : pts[i+1]);
      const dx = b[0]-a[0], dy = b[1]-a[1], dz = b[2]-a[2], l = Math.hypot(dx, dy, dz);
      T.push(l > 1e-9 ? [dx/l, dy/l, dz/l] : (i > 0 ? T[i-1] : [0, 1, 0]));
    }
    const cross = (a, b) => [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]];
    const dot = (a, b) => a[0]*b[0] + a[1]*b[1] + a[2]*b[2];
    const N = [], B = [];
    const ref = Math.abs(dot(T[0], [1, 0, 0])) > 0.9 ? [0, 0, 1] : [1, 0, 0];
    const n0 = cross(T[0], ref), n0l = Math.hypot(n0[0], n0[1], n0[2]) || 1;
    N.push([n0[0]/n0l, n0[1]/n0l, n0[2]/n0l]);
    B.push(cross(T[0], N[0]));
    for (let i = 1; i < n; i++) {
      const tp = T[i-1], tc = T[i], ax = cross(tp, tc), al = Math.hypot(ax[0], ax[1], ax[2]);
      let nc = N[i-1];
      if (al > 1e-7) {
        const k = [ax[0]/al, ax[1]/al, ax[2]/al], ang = Math.atan2(al, Math.max(-1, Math.min(1, dot(tp, tc))));
        const cA = Math.cos(ang), sA = Math.sin(ang), kxn = cross(k, nc), kdn = dot(k, nc);
        nc = [nc[0]*cA + kxn[0]*sA + k[0]*kdn*(1-cA), nc[1]*cA + kxn[1]*sA + k[1]*kdn*(1-cA), nc[2]*cA + kxn[2]*sA + k[2]*kdn*(1-cA)];
      }
      const p = dot(nc, tc);
      nc = [nc[0]-tc[0]*p, nc[1]-tc[1]*p, nc[2]-tc[2]*p];
      const nl = Math.hypot(nc[0], nc[1], nc[2]);
      N.push(nl > 1e-9 ? [nc[0]/nl, nc[1]/nl, nc[2]/nl] : N[i-1]);
      B.push(cross(tc, N[i]));
    }
    const cols = segs + 1, ring = [], v = [];
    for (let i = 0; i < n; i++) {
      const vc = tot > 1e-9 ? arc[i]/tot : i/(n-1), p = pts[i], ni = N[i], bi = B[i], r = rad[i];
      for (let j = 0; j <= segs; j++) {
        const u = j / segs, th = u * 2 * Math.PI, ct = Math.cos(th), st = Math.sin(th);
        const dx = ni[0]*ct + bi[0]*st, dy = ni[1]*ct + bi[1]*st, dz = ni[2]*ct + bi[2]*st;
        ring.push([p[0]+dx*r, p[1]+dy*r, p[2]+dz*r, dx, dy, dz, u, vc]);
      }
    }
    const emitV = (vt) => pushPNU(v, vt[0], vt[1], vt[2], vt[3], vt[4], vt[5], vt[6], vt[7]);
    for (let i = 0; i < n - 1; i++) {
      for (let j = 0; j < segs; j++) {
        const a = ring[i*cols+j], b = ring[i*cols+j+1], c = ring[(i+1)*cols+j], d = ring[(i+1)*cols+j+1];
        emitV(a); emitV(b); emitV(d); emitV(a); emitV(d); emitV(c);
      }
    }
    const addCap = (idx, flip) => {
      const r = rad[idx]; if (r <= 1e-6) return;
      const p = pts[idx], ni = N[idx], bi = B[idx], ti = flip ? [-T[idx][0], -T[idx][1], -T[idx][2]] : T[idx];
      for (let j = 0; j < segs; j++) {
        const th0 = (j/segs)*2*Math.PI, th1 = ((j+1)/segs)*2*Math.PI;
        const p1 = [p[0]+(ni[0]*Math.cos(th0)+bi[0]*Math.sin(th0))*r, p[1]+(ni[1]*Math.cos(th0)+bi[1]*Math.sin(th0))*r, p[2]+(ni[2]*Math.cos(th0)+bi[2]*Math.sin(th0))*r];
        const p2 = [p[0]+(ni[0]*Math.cos(th1)+bi[0]*Math.sin(th1))*r, p[1]+(ni[1]*Math.cos(th1)+bi[1]*Math.sin(th1))*r, p[2]+(ni[2]*Math.cos(th1)+bi[2]*Math.sin(th1))*r];
        const a = flip ? p2 : p1, b = flip ? p1 : p2;
        pushPNU(v, p[0], p[1], p[2], ti[0], ti[1], ti[2], 0.5, 0.5);
        pushPNU(v, a[0], a[1], a[2], ti[0], ti[1], ti[2], 0.5, 0.5);
        pushPNU(v, b[0], b[1], b[2], ti[0], ti[1], ti[2], 0.5, 0.5);
      }
    };
    addCap(0, true); addCap(n - 1, false);
    return new Float32Array(v);
  }
  function appendSmoothRingsJS(rings, vCoords) {
    const n = rings.length, m = rings[0].length, cols = m + 1;
    const cross = (a, b) => [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]];
    const nrm = Array.from({ length: n }, () => new Array(cols));
    for (let i = 0; i < n; i++) {
      for (let j = 0; j < m; j++) {
        const pj = rings[i][(j + m - 1) % m], nj = rings[i][(j + 1) % m];
        const tj = [nj[0]-pj[0], nj[1]-pj[1], nj[2]-pj[2]];
        const a = i === 0 ? rings[0][j] : (i === n-1 ? rings[n-2][j] : rings[i-1][j]);
        const b = i === 0 ? rings[1][j] : (i === n-1 ? rings[n-1][j] : rings[i+1][j]);
        const ti = [b[0]-a[0], b[1]-a[1], b[2]-a[2]];
        const c = cross(ti, tj), l = Math.hypot(c[0], c[1], c[2]);
        nrm[i][j] = l > 1e-9 ? [c[0]/l, c[1]/l, c[2]/l] : [0, 1, 0];
      }
      nrm[i][m] = nrm[i][0];
    }
    const v = [];
    const emit = (i, j) => {
      const p = rings[i][j % m], nm = nrm[i][j];
      pushPNU(v, p[0], p[1], p[2], nm[0], nm[1], nm[2], j / m, vCoords[i]);
    };
    for (let i = 0; i < n - 1; i++) {
      for (let j = 0; j < m; j++) {
        emit(i, j); emit(i, j+1); emit(i+1, j+1);
        emit(i, j); emit(i+1, j+1); emit(i+1, j);
      }
    }
    const addCap = (idx, flip) => {
      if (m < 3) return;
      let cx = 0, cy = 0, cz = 0;
      for (const p of rings[idx]) { cx += p[0]; cy += p[1]; cz += p[2]; }
      cx /= m; cy /= m; cz /= m;
      const d = flip
        ? [rings[0][0][0]-rings[1][0][0], rings[0][0][1]-rings[1][0][1], rings[0][0][2]-rings[1][0][2]]
        : [rings[n-1][0][0]-rings[n-2][0][0], rings[n-1][0][1]-rings[n-2][0][1], rings[n-1][0][2]-rings[n-2][0][2]];
      const dl = Math.hypot(d[0], d[1], d[2]) || 1;
      const fn = [d[0]/dl, d[1]/dl, d[2]/dl];
      for (let j = 0; j < m; j++) {
        const p1 = rings[idx][j], p2 = rings[idx][(j+1)%m];
        const a = flip ? p2 : p1, b = flip ? p1 : p2;
        pushPNU(v, cx, cy, cz, fn[0], fn[1], fn[2], 0.5, 0.5);
        pushPNU(v, a[0], a[1], a[2], fn[0], fn[1], fn[2], 0.5, 0.5);
        pushPNU(v, b[0], b[1], b[2], fn[0], fn[1], fn[2], 0.5, 0.5);
      }
    };
    addCap(0, true); addCap(n - 1, false);
    return new Float32Array(v);
  }
  function buildSweepProfileVertsJS(profile, holes) {
    if (!profile || profile.length < 3 || !holes || !holes.length || Math.floor(holes[0].length / 2) < 2) return buildUnitBoxJS();
    const packed = holes[0], n = Math.floor(packed.length / 2), twRing = holes[1] || [];
    const pts = [], scales = [], twists = [], arc = [0];
    for (let i = 0; i < n; i++) {
      pts.push([packed[i*2][0], packed[i*2][1], packed[i*2+1][0]]);
      scales.push(Math.max(0, packed[i*2+1][1]));
      twists.push(i < twRing.length ? twRing[i][0] : 0);
      if (i > 0) arc.push(arc[i-1] + Math.hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1], pts[i][2]-pts[i-1][2]));
    }
    const tot = arc[n-1];
    const cross = (a, b) => [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]];
    const dot = (a, b) => a[0]*b[0] + a[1]*b[1] + a[2]*b[2];
    const T = [];
    for (let i = 0; i < n; i++) {
      const a = i === 0 ? pts[0] : (i === n-1 ? pts[n-2] : pts[i-1]);
      const b = i === 0 ? pts[1] : (i === n-1 ? pts[n-1] : pts[i+1]);
      const dx = b[0]-a[0], dy = b[1]-a[1], dz = b[2]-a[2], l = Math.hypot(dx, dy, dz);
      T.push(l > 1e-9 ? [dx/l, dy/l, dz/l] : (i > 0 ? T[i-1] : [0, 1, 0]));
    }
    const N = [], B = [];
    const ref = Math.abs(dot(T[0], [1, 0, 0])) > 0.9 ? [0, 0, 1] : [1, 0, 0];
    const n0 = cross(T[0], ref), n0l = Math.hypot(n0[0], n0[1], n0[2]) || 1;
    N.push([n0[0]/n0l, n0[1]/n0l, n0[2]/n0l]); B.push(cross(T[0], N[0]));
    for (let i = 1; i < n; i++) {
      const tp = T[i-1], tc = T[i], ax = cross(tp, tc), al = Math.hypot(ax[0], ax[1], ax[2]);
      let nc = N[i-1];
      if (al > 1e-7) {
        const k = [ax[0]/al, ax[1]/al, ax[2]/al], ang = Math.atan2(al, Math.max(-1, Math.min(1, dot(tp, tc))));
        const cA = Math.cos(ang), sA = Math.sin(ang), kxn = cross(k, nc), kdn = dot(k, nc);
        nc = [nc[0]*cA + kxn[0]*sA + k[0]*kdn*(1-cA), nc[1]*cA + kxn[1]*sA + k[1]*kdn*(1-cA), nc[2]*cA + kxn[2]*sA + k[2]*kdn*(1-cA)];
      }
      const p = dot(nc, tc); nc = [nc[0]-tc[0]*p, nc[1]-tc[1]*p, nc[2]-tc[2]*p];
      const nl = Math.hypot(nc[0], nc[1], nc[2]);
      N.push(nl > 1e-9 ? [nc[0]/nl, nc[1]/nl, nc[2]/nl] : N[i-1]);
      B.push(cross(tc, N[i]));
    }
    const rings = [], vCoords = [];
    for (let i = 0; i < n; i++) {
      vCoords.push(tot > 1e-9 ? arc[i]/tot : i/(n-1));
      const p = pts[i], ni = N[i], bi = B[i], sc = scales[i], tw = twists[i];
      const ct = Math.cos(tw), st = Math.sin(tw);
      rings.push(profile.map(q => {
        const qx = (q[0]*ct - q[1]*st)*sc, qy = (q[0]*st + q[1]*ct)*sc;
        return [p[0]+ni[0]*qx+bi[0]*qy, p[1]+ni[1]*qx+bi[1]*qy, p[2]+ni[2]*qx+bi[2]*qy];
      }));
    }
    return appendSmoothRingsJS(rings, vCoords);
  }
  function buildLoftVertsJS(rings2D, heights) {
    if (!rings2D || rings2D.length < 2) return buildUnitBoxJS();
    let m = 0; for (const r of rings2D) if (r.length > m) m = r.length;
    if (m < 3) return buildUnitBoxJS();
    const rings = [], vCoords = [];
    for (let i = 0; i < rings2D.length; i++) {
      const y = (heights && i < heights.length) ? heights[i][0] : i / (rings2D.length - 1);
      vCoords.push(i / (rings2D.length - 1));
      const src = rings2D[i];
      const r3 = [];
      for (let j = 0; j < m; j++) {
        const f = j / m * src.length, i0 = Math.floor(f) % src.length, i1 = (i0 + 1) % src.length, t = f - Math.floor(f);
        r3.push([src[i0][0]+(src[i1][0]-src[i0][0])*t, y, src[i0][1]+(src[i1][1]-src[i0][1])*t]);
      }
      rings.push(r3);
    }
    return appendSmoothRingsJS(rings, vCoords);
  }
  function buildPatchVertsJS(w, h, segsX, profile) {
    w = Math.max(0.001, w); h = Math.max(0.001, h);
    segsX = Math.max(2, Math.min(64, segsX >= 2 ? segsX : 16));
    let segsY = 16, arch = 0, cup = 0, twist = 0, wave = 0;
    if (profile && profile.length >= 1) { segsY = Math.max(2, Math.min(64, Math.round(profile[0][0]) >= 2 ? Math.round(profile[0][0]) : 16)); arch = profile[0][1]; }
    if (profile && profile.length >= 2) { cup = profile[1][0]; twist = profile[1][1]; }
    if (profile && profile.length >= 3) { wave = profile[2][0]; }
    const cols = segsX + 1, rows = segsY + 1, g = [];
    for (let iy = 0; iy < rows; iy++) {
      const v = iy / segsY;
      for (let ix = 0; ix < cols; ix++) {
        const u = ix / segsX, s = (u - 0.5) * 2;
        let x = (u - 0.5) * w, y = v * h, z = arch * v * v + cup * s * s + wave * Math.sin(v * Math.PI * 4) * s;
        if (Math.abs(twist) > 1e-6) { const ca = Math.cos(twist * v), sa = Math.sin(twist * v); const nx = x * ca - z * sa; z = x * sa + z * ca; x = nx; }
        g.push([x, y, z]);
      }
    }
    const cross = (a, b) => [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]];
    const vtx = [];
    for (let iy = 0; iy < rows; iy++) {
      for (let ix = 0; ix < cols; ix++) {
        const p = g[iy*cols+ix];
        const px0 = g[iy*cols+Math.max(0, ix-1)], px1 = g[iy*cols+Math.min(segsX, ix+1)];
        const py0 = g[Math.max(0, iy-1)*cols+ix], py1 = g[Math.min(segsY, iy+1)*cols+ix];
        const nm = cross([px1[0]-px0[0], px1[1]-px0[1], px1[2]-px0[2]], [py1[0]-py0[0], py1[1]-py0[1], py1[2]-py0[2]]);
        const l = Math.hypot(nm[0], nm[1], nm[2]) || 1;
        vtx.push([p[0], p[1], p[2], nm[0]/l, nm[1]/l, nm[2]/l, ix/segsX, iy/segsY]);
      }
    }
    const out = [];
    const emit = (t) => pushPNU(out, t[0], t[1], t[2], t[3], t[4], t[5], t[6], t[7]);
    for (let iy = 0; iy < segsY; iy++) for (let ix = 0; ix < segsX; ix++) {
      const a = vtx[iy*cols+ix], b = vtx[iy*cols+ix+1], c = vtx[(iy+1)*cols+ix], d = vtx[(iy+1)*cols+ix+1];
      emit(a); emit(b); emit(d); emit(a); emit(d); emit(c);
    }
    return new Float32Array(out);
  }
  function applyDeformVertsJS(data, deform) {
    if (!deform || (Math.abs(deform[0])<=1e-6 && Math.abs(deform[1])<=1e-6 && Math.abs(deform[2])<=1e-6 && Math.abs(deform[3])<=1e-6 && Math.abs(deform[4]||0)<=1e-6)) return data;
    const out = new Float32Array(data);
    let mnX = Infinity, mxX = -Infinity, mnY = Infinity, mxY = -Infinity;
    for (let i = 0; i < out.length; i += 8) { mnX = Math.min(mnX, out[i]); mxX = Math.max(mxX, out[i]); mnY = Math.min(mnY, out[i+1]); mxY = Math.max(mxY, out[i+1]); }
    const spanX = Math.max(1e-6, mxX - mnX), spanY = Math.max(1e-6, mxY - mnY);
    const [arch, cup, twist, wave, noiseAmp = 0] = deform;
    for (let i = 0; i < out.length; i += 8) {
      let x = out[i], y = out[i+1], z = out[i+2];
      if (Math.abs(noiseAmp) > 1e-6) {
        const d = (0.55*Math.sin(x*13.1+y*7.3+z*5.7) + 0.30*Math.sin(x*23.7-y*17.9+z*11.3) + 0.15*Math.cos(x*31.3+y*29.1-z*19.7)) * noiseAmp;
        x += out[i+3] * d; y += out[i+4] * d; z += out[i+5] * d;
      }
      const u = (x - mnX) / spanX - 0.5, v = (y - mnY) / spanY, s = u * 2;
      z += arch * v * v + cup * s * s + wave * Math.sin(v * Math.PI * 4) * s;
      if (Math.abs(twist) > 1e-6) { const ca = Math.cos(twist * v), sa = Math.sin(twist * v); const nx = x * ca - z * sa; z = x * sa + z * ca; x = nx; }
      out[i] = x; out[i+1] = y; out[i+2] = z;
    }
    for (let i = 0; i + 23 < out.length; i += 24) {
      const e1 = [out[i+8]-out[i], out[i+9]-out[i+1], out[i+10]-out[i+2]];
      const e2 = [out[i+16]-out[i], out[i+17]-out[i+1], out[i+18]-out[i+2]];
      let cx = e1[1]*e2[2]-e1[2]*e2[1], cy = e1[2]*e2[0]-e1[0]*e2[2], cz = e1[0]*e2[1]-e1[1]*e2[0];
      const cl = Math.hypot(cx, cy, cz);
      if (cl > 1e-9) {
        if (cx*out[i+3]+cy*out[i+4]+cz*out[i+5] < 0) { cx = -cx; cy = -cy; cz = -cz; }
        for (const k of [0, 8, 16]) { out[i+k+3] = cx/cl; out[i+k+4] = cy/cl; out[i+k+5] = cz/cl; }
      }
    }
    return out;
  }
  function buildSurfaceVertsJS(rowsPacked) {
    const rows = rowsPacked ? rowsPacked.length : 0;
    if (rows < 2) return buildUnitBoxJS();
    let cols = Math.floor(rowsPacked[0].length / 2);
    for (const r of rowsPacked) cols = Math.min(cols, Math.floor(r.length / 2));
    if (cols < 2) return buildUnitBoxJS();
    const g = [];
    for (let iy = 0; iy < rows; iy++) {
      const r = rowsPacked[iy];
      for (let ix = 0; ix < cols; ix++) g.push([r[ix*2][0], r[ix*2][1], r[ix*2+1][0]]);
    }
    const cross = (a, b) => [a[1]*b[2]-a[2]*b[1], a[2]*b[0]-a[0]*b[2], a[0]*b[1]-a[1]*b[0]];
    const vtx = [];
    for (let iy = 0; iy < rows; iy++) {
      for (let ix = 0; ix < cols; ix++) {
        const p = g[iy*cols+ix];
        const px0 = g[iy*cols+Math.max(0, ix-1)], px1 = g[iy*cols+Math.min(cols-1, ix+1)];
        const py0 = g[Math.max(0, iy-1)*cols+ix], py1 = g[Math.min(rows-1, iy+1)*cols+ix];
        const nm = cross([px1[0]-px0[0], px1[1]-px0[1], px1[2]-px0[2]], [py1[0]-py0[0], py1[1]-py0[1], py1[2]-py0[2]]);
        const l = Math.hypot(nm[0], nm[1], nm[2]) || 1;
        vtx.push([p[0], p[1], p[2], nm[0]/l, nm[1]/l, nm[2]/l, ix/(cols-1), iy/(rows-1)]);
      }
    }
    const out = [];
    const emit = (t) => pushPNU(out, t[0], t[1], t[2], t[3], t[4], t[5], t[6], t[7]);
    for (let iy = 0; iy < rows - 1; iy++) for (let ix = 0; ix < cols - 1; ix++) {
      const a = vtx[iy*cols+ix], b = vtx[iy*cols+ix+1], c = vtx[(iy+1)*cols+ix], d = vtx[(iy+1)*cols+ix+1];
      emit(a); emit(b); emit(d); emit(a); emit(d); emit(c);
    }
    return new Float32Array(out);
  }
  function resolveWorldPropMeshJS(p) {
    const hasDef = p.meshDeform && (Math.abs(p.meshDeform[0])>1e-6 || Math.abs(p.meshDeform[1])>1e-6 || Math.abs(p.meshDeform[2])>1e-6 || Math.abs(p.meshDeform[3])>1e-6 || Math.abs(p.meshDeform[4]||0)>1e-6);
    if (p.meshKind === 6 || p.meshKind === 7 || p.meshKind === 8 || p.meshKind === 9 || p.meshKind === 10 || p.meshKind === 11 || p.meshKind === 12 || p.meshKind === 13 || hasDef) {
      const dKey = hasDef ? (":d" + p.meshDeform.map(v => v.toFixed(4)).join(",")) : "";
      const key = (p.meshKind === 6 ? ("b:" + p.meshSize.join(",") + "," + p.meshRadius) : p.meshKind === 7 ? ("l:" + p.meshSegments + ":" + JSON.stringify(p.meshProfile)) : p.meshKind === 9 ? ("s:" + p.meshSegments + ":" + JSON.stringify(p.meshProfile)) : p.meshKind === 10 ? ("sp:" + JSON.stringify(p.meshProfile) + ":" + JSON.stringify(p.meshHoles)) : p.meshKind === 11 ? ("lf:" + JSON.stringify(p.meshProfile) + ":" + JSON.stringify(p.meshHoles)) : p.meshKind === 12 ? ("pt:" + p.meshSize[0] + "," + p.meshSize[1] + "," + p.meshSegments + ":" + JSON.stringify(p.meshProfile)) : p.meshKind === 13 ? ("sf:" + JSON.stringify(p.meshHoles)) : ("e:" + p.meshSize[2] + ":" + JSON.stringify(p.meshProfile) + ":" + JSON.stringify(p.meshHoles))) + dKey;
      let pm = dynWorldPrims.get(key);
      if (!pm) {
        const raw = p.meshKind === 6 ? buildBevelVertsJS(p.meshSize[0], p.meshSize[1], p.meshSize[2], p.meshRadius) : p.meshKind === 7 ? buildLatheVertsJS(p.meshProfile, p.meshSegments) : p.meshKind === 9 ? buildSweepVertsJS(p.meshProfile, p.meshSegments) : p.meshKind === 10 ? buildSweepProfileVertsJS(p.meshProfile, p.meshHoles) : p.meshKind === 11 ? buildLoftVertsJS(p.meshHoles, p.meshProfile) : p.meshKind === 12 ? buildPatchVertsJS(p.meshSize[0], p.meshSize[1], p.meshSegments, p.meshProfile) : p.meshKind === 13 ? buildSurfaceVertsJS(p.meshHoles) : buildExtrudeVertsJS(p.meshProfile, p.meshHoles, p.meshSize[2]);
        const data = hasDef ? applyDeformVertsJS(raw, p.meshDeform) : raw;
        const vao = gl.createVertexArray(), vbo = gl.createBuffer();
        gl.bindVertexArray(vao); gl.bindBuffer(gl.ARRAY_BUFFER, vbo);
        gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
        gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 32, 0);
        gl.enableVertexAttribArray(1); gl.vertexAttribPointer(1, 3, gl.FLOAT, false, 32, 12);
        gl.enableVertexAttribArray(2); gl.vertexAttribPointer(2, 2, gl.FLOAT, false, 32, 24);
        pm = { vao, count: data.length / 8 };
        dynWorldPrims.set(key, pm);
      }
      return { pm, scale: p.scale };
    }
    const pm = worldPrims[p.meshKind];
    if (!pm) return null;
    return { pm, scale: [p.meshSize[0]*p.scale[0], p.meshSize[1]*p.scale[1]*(p.meshKind===4?0.5:1), p.meshSize[2]*p.scale[2]] };
  }
  function buildUnitBoxJS() {
    const v = [];
    pushQuadPNU(v, [-0.5,-0.5, 0.5], [ 0.5,-0.5, 0.5], [ 0.5, 0.5, 0.5], [-0.5, 0.5, 0.5], [ 0, 0, 1]);
    pushQuadPNU(v, [ 0.5,-0.5,-0.5], [-0.5,-0.5,-0.5], [-0.5, 0.5,-0.5], [ 0.5, 0.5,-0.5], [ 0, 0,-1]);
    pushQuadPNU(v, [ 0.5,-0.5, 0.5], [ 0.5,-0.5,-0.5], [ 0.5, 0.5,-0.5], [ 0.5, 0.5, 0.5], [ 1, 0, 0]);
    pushQuadPNU(v, [-0.5,-0.5,-0.5], [-0.5,-0.5, 0.5], [-0.5, 0.5, 0.5], [-0.5, 0.5,-0.5], [-1, 0, 0]);
    pushQuadPNU(v, [-0.5, 0.5, 0.5], [ 0.5, 0.5, 0.5], [ 0.5, 0.5,-0.5], [-0.5, 0.5,-0.5], [ 0, 1, 0]);
    pushQuadPNU(v, [-0.5,-0.5,-0.5], [ 0.5,-0.5,-0.5], [ 0.5,-0.5, 0.5], [-0.5,-0.5, 0.5], [ 0,-1, 0]);
    return new Float32Array(v);
  }
  function buildUnitSphereJS(segs, rings) {
    const v = [];
    for (let r = 0; r < rings; r++) {
      const t0 = r / rings, t1 = (r + 1) / rings;
      const y0 = Math.cos(t0 * Math.PI), sr0 = Math.sin(t0 * Math.PI);
      const y1 = Math.cos(t1 * Math.PI), sr1 = Math.sin(t1 * Math.PI);
      for (let s = 0; s < segs; s++) {
        const u0 = s / segs, u1 = (s + 1) / segs;
        const c0 = Math.cos(u0 * 2 * Math.PI), sn0 = Math.sin(u0 * 2 * Math.PI);
        const c1 = Math.cos(u1 * 2 * Math.PI), sn1 = Math.sin(u1 * 2 * Math.PI);
        const a = [sr0*c0, y0, sr0*sn0], b = [sr0*c1, y0, sr0*sn1], c = [sr1*c1, y1, sr1*sn1], d = [sr1*c0, y1, sr1*sn0];
        pushPNU(v, a[0], a[1], a[2], a[0], a[1], a[2], u0, t0);
        pushPNU(v, c[0], c[1], c[2], c[0], c[1], c[2], u1, t1);
        pushPNU(v, b[0], b[1], b[2], b[0], b[1], b[2], u1, t0);
        pushPNU(v, a[0], a[1], a[2], a[0], a[1], a[2], u0, t0);
        pushPNU(v, d[0], d[1], d[2], d[0], d[1], d[2], u0, t1);
        pushPNU(v, c[0], c[1], c[2], c[0], c[1], c[2], u1, t1);
      }
    }
    return new Float32Array(v);
  }
  function buildUnitCylinderJS(segs) {
    const v = [];
    for (let s = 0; s < segs; s++) {
      const u0 = s / segs, u1 = (s + 1) / segs;
      const c0 = Math.cos(u0 * 2 * Math.PI), s0 = Math.sin(u0 * 2 * Math.PI);
      const c1 = Math.cos(u1 * 2 * Math.PI), s1 = Math.sin(u1 * 2 * Math.PI);
      pushPNU(v, c0,-0.5,s0, c0,0,s0, u0,0); pushPNU(v, c1, 0.5,s1, c1,0,s1, u1,1); pushPNU(v, c1,-0.5,s1, c1,0,s1, u1,0);
      pushPNU(v, c0,-0.5,s0, c0,0,s0, u0,0); pushPNU(v, c0, 0.5,s0, c0,0,s0, u0,1); pushPNU(v, c1, 0.5,s1, c1,0,s1, u1,1);
      pushPNU(v, 0, 0.5,0, 0, 1,0, 0.5,0.5); pushPNU(v, c0, 0.5,s0, 0, 1,0, 0.5+0.5*c0,0.5+0.5*s0); pushPNU(v, c1, 0.5,s1, 0, 1,0, 0.5+0.5*c1,0.5+0.5*s1);
      pushPNU(v, 0,-0.5,0, 0,-1,0, 0.5,0.5); pushPNU(v, c1,-0.5,s1, 0,-1,0, 0.5+0.5*c1,0.5+0.5*s1); pushPNU(v, c0,-0.5,s0, 0,-1,0, 0.5+0.5*c0,0.5+0.5*s0);
    }
    return new Float32Array(v);
  }
  function buildUnitCapsuleJS(segs, rings) {
    const v = [], bh = 0.5;
    for (let s = 0; s < segs; s++) {
      const u0 = s / segs, u1 = (s + 1) / segs;
      const c0 = Math.cos(u0 * 2 * Math.PI), s0 = Math.sin(u0 * 2 * Math.PI);
      const c1 = Math.cos(u1 * 2 * Math.PI), s1 = Math.sin(u1 * 2 * Math.PI);
      pushPNU(v, c0,-bh,s0, c0,0,s0, u0,0.25); pushPNU(v, c1, bh,s1, c1,0,s1, u1,0.75); pushPNU(v, c1,-bh,s1, c1,0,s1, u1,0.25);
      pushPNU(v, c0,-bh,s0, c0,0,s0, u0,0.25); pushPNU(v, c0, bh,s0, c0,0,s0, u0,0.75); pushPNU(v, c1, bh,s1, c1,0,s1, u1,0.75);
    }
    for (const sign of [1, -1]) {
      for (let r = 0; r < rings; r++) {
        const t0 = r / rings, t1 = (r + 1) / rings;
        const y0 = sign * Math.sin(t0 * Math.PI * 0.5), sr0 = Math.cos(t0 * Math.PI * 0.5);
        const y1 = sign * Math.sin(t1 * Math.PI * 0.5), sr1 = Math.cos(t1 * Math.PI * 0.5);
        for (let s = 0; s < segs; s++) {
          const u0 = s / segs, u1 = (s + 1) / segs;
          const c0 = Math.cos(u0 * 2 * Math.PI), s0 = Math.sin(u0 * 2 * Math.PI);
          const c1 = Math.cos(u1 * 2 * Math.PI), s1 = Math.sin(u1 * 2 * Math.PI);
          const py0 = sign * bh + y0, py1 = sign * bh + y1;
          pushPNU(v, sr0*c0,py0,sr0*s0, sr0*c0,y0,sr0*s0, u0,t0); pushPNU(v, sr1*c1,py1,sr1*s1, sr1*c1,y1,sr1*s1, u1,t1); pushPNU(v, sr0*c1,py0,sr0*s1, sr0*c1,y0,sr0*s1, u1,t0);
          pushPNU(v, sr0*c0,py0,sr0*s0, sr0*c0,y0,sr0*s0, u0,t0); pushPNU(v, sr1*c0,py1,sr1*s0, sr1*c0,y1,sr1*s0, u0,t1); pushPNU(v, sr1*c1,py1,sr1*s1, sr1*c1,y1,sr1*s1, u1,t1);
        }
      }
    }
    return new Float32Array(v);
  }
  let worldPost = null;
  function buildLightVPJS(sd, cp, props) {
    let minX = 1e9, minY = 1e9, minZ = 1e9, maxX = -1e9, maxY = -1e9, maxZ = -1e9, hasOp = false;
    for (const p of (props || [])) {
      if (p.blend || blended(p) || !p.meshKind) continue;
      let lx0 = -0.5, ly0 = -0.5, lz0 = -0.5, lx1 = 0.5, ly1 = 0.5, lz1 = 0.5;
      const sx = Math.abs(p.scale[0]), sy = Math.abs(p.scale[1]), sz = Math.abs(p.scale[2]);
      if (p.meshKind === 1 || p.meshKind === 6) {
        lx1 = 0.5*Math.abs(p.meshSize[0])*sx; ly1 = 0.5*Math.abs(p.meshSize[1])*sy; lz1 = 0.5*Math.abs(p.meshSize[2])*sz;
        lx0 = -lx1; ly0 = -ly1; lz0 = -lz1;
      } else if (p.meshKind === 2 || p.meshKind === 3 || p.meshKind === 4) {
        lx1 = Math.abs(p.meshSize[0])*sx; lz1 = Math.abs(p.meshSize[2])*sz;
        ly1 = Math.abs(p.meshSize[1])*sy * (p.meshKind === 3 ? 0.5 : 1) + (p.meshKind === 4 ? Math.abs(p.meshSize[0])*sy : 0);
        lx0 = -lx1; ly0 = -ly1; lz0 = -lz1;
      } else if (p.meshKind === 5) {
        const r = (Math.abs(p.meshSize[0]) + Math.abs(p.meshSize[1])) * Math.max(sx, sz);
        lx1 = r; lz1 = r; ly1 = Math.abs(p.meshSize[1])*sy; lx0 = -lx1; ly0 = -ly1; lz0 = -lz1;
      } else if (p.meshKind === 7 && p.meshProfile.length > 0) {
        let mr = 0; ly0 = ly1 = p.meshProfile[0][1];
        for (const q of p.meshProfile) { mr = Math.max(mr, Math.abs(q[0])); ly0 = Math.min(ly0, q[1]); ly1 = Math.max(ly1, q[1]); }
        lx0 = -mr*sx; lx1 = mr*sx; ly0 *= sy; ly1 *= sy; lz0 = -mr*sz; lz1 = mr*sz;
      } else if (p.meshKind === 8 && p.meshProfile.length > 0) {
        lx0 = lx1 = p.meshProfile[0][0]; ly0 = ly1 = p.meshProfile[0][1];
        for (const q of p.meshProfile) { lx0 = Math.min(lx0, q[0]); lx1 = Math.max(lx1, q[0]); ly0 = Math.min(ly0, q[1]); ly1 = Math.max(ly1, q[1]); }
        lx0 *= sx; lx1 *= sx; ly0 *= sy; ly1 *= sy; lz1 = 0.5*Math.max(0.001, Math.abs(p.meshSize[2]))*sz; lz0 = -lz1;
      } else if (p.meshKind === 9 && p.meshProfile.length >= 4) {
        lx0 = lx1 = p.meshProfile[0][0]; ly0 = ly1 = p.meshProfile[0][1]; lz0 = lz1 = p.meshProfile[1][0];
        let mr = Math.abs(p.meshProfile[1][1]);
        for (let i = 2; i + 1 < p.meshProfile.length; i += 2) {
          const px = p.meshProfile[i][0], py = p.meshProfile[i][1], pz = p.meshProfile[i+1][0], r = Math.abs(p.meshProfile[i+1][1]);
          lx0 = Math.min(lx0, px); lx1 = Math.max(lx1, px); ly0 = Math.min(ly0, py); ly1 = Math.max(ly1, py); lz0 = Math.min(lz0, pz); lz1 = Math.max(lz1, pz); mr = Math.max(mr, r);
        }
        lx0 = (lx0 - mr)*sx; lx1 = (lx1 + mr)*sx; ly0 = (ly0 - mr)*sy; ly1 = (ly1 + mr)*sy; lz0 = (lz0 - mr)*sz; lz1 = (lz1 + mr)*sz;
      }
      for (const cx of [lx0, lx1]) for (const cy of [ly0, ly1]) for (const cz of [lz0, lz1]) {
        const rp = rotEulerJS([cx, cy, cz], p.rot);
        const wx = p.pos[0] + rp[0], wy = p.pos[1] + rp[1], wz = p.pos[2] + rp[2];
        minX = Math.min(minX, wx); minY = Math.min(minY, wy); minZ = Math.min(minZ, wz);
        maxX = Math.max(maxX, wx); maxY = Math.max(maxY, wy); maxZ = Math.max(maxZ, wz);
        hasOp = true;
      }
    }
    let tx0 = cp[0], ty0 = 0, tz0 = cp[2], half = 22, near = 1, far = 65;
    if (hasOp) {
      tx0 = 0.5*(minX+maxX); ty0 = 0.5*(minY+maxY); tz0 = 0.5*(minZ+maxZ);
      const rad = Math.max(2, Math.min(28, 0.5*Math.hypot(maxX-minX, maxY-minY, maxZ-minZ)));
      half = rad * 1.1; near = 0.5; far = rad * 5;
    }
    let fx = sd[0], fy = sd[1], fz = sd[2];
    const ln = Math.hypot(fx, fy, fz);
    if (ln < 1e-6) { fx = -0.45; fy = -0.80; fz = -0.35; const l2 = Math.hypot(fx, fy, fz); fx /= l2; fy /= l2; fz /= l2; }
    else { fx /= ln; fy /= ln; fz /= ln; }
    const dist = 0.5 * (near + far);
    const ex = tx0 - fx * dist, ey = ty0 - fy * dist, ez = tz0 - fz * dist;
    const zx = -fx, zy = -fy, zz = -fz;
    const upx = 0, upy = Math.abs(fy) > 0.99 ? 0 : 1, upz = Math.abs(fy) > 0.99 ? 1 : 0;
    let rx = upy * zz - upz * zy, ry = upz * zx - upx * zz, rz = upx * zy - upy * zx;
    const rl = Math.hypot(rx, ry, rz) || 1;
    rx /= rl; ry /= rl; rz /= rl;
    const ux = zy * rz - zz * ry, uy = zz * rx - zx * rz, uz = zx * ry - zy * rx;
    const ih = 1 / half, inf = 1 / (far - near);
    const tx = -(rx * ex + ry * ey + rz * ez), ty = -(ux * ex + uy * ey + uz * ez), tz = -(zx * ex + zy * ey + zz * ez);
    return new Float32Array([
      rx * ih, ux * ih, -2 * zx * inf, 0,
      ry * ih, uy * ih, -2 * zy * inf, 0,
      rz * ih, uz * ih, -2 * zz * inf, 0,
      tx * ih, ty * ih, -(2 * tz + near + far) * inf, 1,
    ]);
  }
  function makePostColorTex(w, h, useFloat) {
    const t = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, t);
    gl.texImage2D(gl.TEXTURE_2D, 0, useFloat ? gl.RGBA16F : gl.RGBA8, w, h, 0, gl.RGBA, useFloat ? gl.HALF_FLOAT : gl.UNSIGNED_BYTE, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    return t;
  }
  function ensureWorldPostFBOs(fbW, fbH) {
    if (!worldPost) return false;
    if (worldPost.hdrFBO && worldPost.w === fbW && worldPost.h === fbH) return true;
    const p = worldPost;
    if (p.hdrTex) gl.deleteTexture(p.hdrTex);
    if (p.hdrRBO) gl.deleteRenderbuffer(p.hdrRBO);
    if (p.hdrFBO) gl.deleteFramebuffer(p.hdrFBO);
    for (let i = 0; i < 4; i++) {
      if (p.blTex[i]) gl.deleteTexture(p.blTex[i]);
      if (p.blFBO[i]) gl.deleteFramebuffer(p.blFBO[i]);
    }
    const useFloat = Boolean(p.extFloat);
    p.hdrFBO = gl.createFramebuffer();
    p.hdrTex = makePostColorTex(fbW, fbH, useFloat);
    p.hdrRBO = gl.createRenderbuffer();
    gl.bindRenderbuffer(gl.RENDERBUFFER, p.hdrRBO);
    gl.renderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT24, fbW, fbH);
    gl.bindFramebuffer(gl.FRAMEBUFFER, p.hdrFBO);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, p.hdrTex, 0);
    gl.framebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, p.hdrRBO);
    let lw = fbW, lh = fbH;
    for (let i = 0; i < 4; i++) {
      lw = Math.max(1, lw >> 1); lh = Math.max(1, lh >> 1);
      p.blW[i] = lw; p.blH[i] = lh;
      p.blFBO[i] = gl.createFramebuffer();
      p.blTex[i] = makePostColorTex(lw, lh, useFloat);
      gl.bindFramebuffer(gl.FRAMEBUFFER, p.blFBO[i]);
      gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, p.blTex[i], 0);
    }
    p.w = fbW; p.h = fbH;
    const ok = gl.checkFramebufferStatus(gl.FRAMEBUFFER) === gl.FRAMEBUFFER_COMPLETE;
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    return ok;
  }
  function ensureWorldPipeline() {
    if (worldProg) return true;
    const vs = "#version 300 es\n" +
      "layout(location=0) in vec3 aPos;\nlayout(location=1) in vec3 aNorm;\nlayout(location=2) in vec2 aUV;\n" +
      "uniform mat4 uLightVP;\nuniform vec3 uObjPos, uObjRot, uObjScale, uCamPos;\nuniform int uIsTorus;\nuniform vec2 uYaw, uPitch, uRoll, uScale;\nuniform float uNear, uFar;\n" +
      "out vec3 vWorldPos, vWorldNorm;\nout vec2 vUV;\nout float vCamZ;\nout vec4 vLightPos;\n" +
      "vec3 rotE(vec3 p, vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}\n" +
      "void main(){vec3 sp=(uIsTorus!=0)?(aPos*uObjScale.x+aNorm*uObjScale.y):(aPos*uObjScale);vec3 wp=rotE(sp,uObjRot)+uObjPos;vec3 invS=1.0/max(abs(uObjScale),vec3(0.0001));vec3 wn=(uIsTorus!=0)?normalize(rotE(aNorm,uObjRot)):normalize(rotE(aNorm*invS,uObjRot));vec3 d=wp-uCamPos;float x1=d.x*uYaw.x-d.z*uYaw.y;float z1=d.x*uYaw.y+d.z*uYaw.x;float y2=d.y*uPitch.x+z1*uPitch.y;float z2=-d.y*uPitch.y+z1*uPitch.x;float x3=x1*uRoll.x+y2*uRoll.y;float y3=-x1*uRoll.y+y2*uRoll.x;float depth=-z2;float ndcZ=((uFar+uNear)*depth-2.0*uFar*uNear)/(uFar-uNear);vWorldPos=wp;vWorldNorm=wn;vUV=aUV;vCamZ=depth;vLightPos=uLightVP*vec4(wp,1.0);gl_Position=vec4(x3*uScale.x,y3*uScale.y,ndcZ,depth);}\n";
    const baseFS = "#version 300 es\nprecision highp float;\n" +
      "in vec3 vWorldPos, vWorldNorm;\nin vec2 vUV;\nin float vCamZ;\nin vec4 vLightPos;\n" +
      "uniform sampler2D uShadowMap, uTex, uRoughMap, uMetalMap, uNormalMap, uEmissiveMap;\nuniform int uHasShadow, uHasTex, uHasRoughMap, uHasMetalMap, uHasNormalMap, uHasEmissiveMap;\nuniform vec2 uUVScale;\nuniform sampler2D uDetailNormalMap, uDetailRoughMap, uHeightMap;\nuniform int uHasDetailNormal, uHasDetailRough, uHasHeight, uAlphaMode;\nuniform float uDetailScale, uParallax;\n" +
      "uniform vec3 uCamPos, uBaseColor, uEmissive, uSunDir, uSunColor, uSkyColor, uHorizonColor;\n" +
      "uniform float uGlow, uRoughness, uMetalness, uOpacity, uSunIntensity, uAmbient, uFog, uTime;\n" +
      "uniform int uPattern, uAdditive, uLightCount;\nuniform vec4 uLightPosI[16];\nuniform vec3 uLightCol[16];\nout vec4 fragColor;\n" +
      "const float PI = 3.14159265;\n" +
      "vec3 toLin(vec3 c){return pow(max(c,vec3(0.0)),vec3(2.2));}\n" +
      "float h21(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}\n" +
      "float _easeNoise2(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.0-2.0*f);float a=h21(i),b=h21(i+vec2(1.0,0.0)),c=h21(i+vec2(0.0,1.0)),d=h21(i+vec2(1.0,1.0));return mix(mix(a,b,f.x),mix(c,d,f.x),f.y);}\n" +
      "float _easeNoise3(vec3 p){vec3 i=floor(p),f=fract(p);f=f*f*(3.0-2.0*f);float n0=_easeNoise2(p.xy+i.z*17.0),n1=_easeNoise2(p.xy+(i.z+1.0)*17.0);return mix(n0,n1,f.z);}\n" +
      "float calcShadow(float ndl){if(uHasShadow==0)return 1.0;vec3 proj=(vLightPos.xyz/max(vLightPos.w,0.0001))*0.5+0.5;if(proj.z>1.0||proj.x<0.0||proj.x>1.0||proj.y<0.0||proj.y>1.0)return 1.0;float bias=max(0.004*(1.0-ndl),0.0012);vec2 tx=1.0/vec2(textureSize(uShadowMap,0));float s=0.0;for(int x=-1;x<=1;x++)for(int y=-1;y<=1;y++){s+=(proj.z-bias<=texture(uShadowMap,proj.xy+vec2(x,y)*tx).r)?1.0:0.0;}return s/9.0;}\n" +
      "vec3 fresnelSchlick(float cosT,vec3 F0){return F0+(1.0-F0)*pow(clamp(1.0-cosT,0.0,1.0),5.0);}\n" +
      "vec3 fresnelSchlickRough(float cosT,vec3 F0,float rough){return F0+(max(vec3(1.0-rough),F0)-F0)*pow(clamp(1.0-cosT,0.0,1.0),5.0);}\n" +
      "vec3 pbrDirect(vec3 N,vec3 V,vec3 L,vec3 albedo,vec3 F0,float rough,float metal){vec3 H=normalize(L+V);float ndl=max(dot(N,L),0.0),ndv=max(dot(N,V),0.001),ndh=max(dot(N,H),0.0),hdv=max(dot(H,V),0.0);float a=rough*rough,a2=a*a,denom=ndh*ndh*(a2-1.0)+1.0;float D=a2/(PI*denom*denom+1e-5);float k=((rough+1.0)*(rough+1.0))/8.0;float G=(ndv/(ndv*(1.0-k)+k))*(ndl/(ndl*(1.0-k)+k));vec3 F=fresnelSchlick(hdv,F0),spec=(D*G*F)/(4.0*ndv*ndl+1e-4),kD=(vec3(1.0)-F)*(1.0-metal);return (kD*albedo/PI+spec)*ndl;}\n" +
      "vec3 sampleEnv(vec3 dir,vec3 sky,vec3 hor,vec3 gnd,float rough){float band=mix(0.12,0.75,rough);float up=smoothstep(0.0,band,dir.y),dn=smoothstep(0.0,-band,dir.y);return mix(mix(hor,sky,up),gnd,dn);}\n" +
      "//__USER_SHADER_DECL__\n" +
      "void main(){vec2 uvScale=(uUVScale.x==0.0&&uUVScale.y==0.0)?vec2(1.0):uUVScale;vec2 uv=vUV*uvScale,d1=dFdx(uv),d2=dFdy(uv);vec2 e1=dFdx(vUV)*uDetailScale,e2=dFdy(vUV)*uDetailScale,shift=vec2(0.0);\n" +
      "vec3 N=normalize(vWorldNorm),V=normalize(uCamPos-vWorldPos),dp1=dFdx(vWorldPos),dp2=dFdy(vWorldPos),p2=cross(dp2,N),p1=cross(N,dp1);vec3 T=p2*d1.x+p1*d2.x,B=p2*d1.y+p1*d2.y;float det=dot(dp1,p2);\n" +
      "if(uHasHeight!=0&&uParallax>0.0&&abs(det)>1e-20){vec2 full=vec2(dot(T,-V),dot(B,-V))/det*(uParallax/max(abs(dot(V,N)),0.25));float at=0.0,depth=1.0-textureGrad(uHeightMap,uv,d1,d2).r,prev=depth;for(int i=0;i<8;i++){if(at>=depth)break;at+=0.125;prev=depth;depth=1.0-textureGrad(uHeightMap,uv+full*at,d1,d2).r;}if(at>0.0){float after=depth-at,before=prev-(at-0.125);at-=0.125*clamp(after/min(after-before,-1e-5),0.0,1.0);}shift=full*at;uv+=shift;shift/=uvScale;}\n" +
      "vec2 duv=(vUV+shift)*uDetailScale;vec3 albL=toLin(uBaseColor);vec3 emTint=(uEmissive.r+uEmissive.g+uEmissive.b>0.001)?toLin(uEmissive):vec3(1.0);vec3 emL=(uHasEmissiveMap!=0)?toLin(textureGrad(uEmissiveMap,uv,d1,d2).rgb)*emTint*max(uGlow,1.0):toLin(uEmissive)*uGlow;\n" +
      "float alpha=clamp(uOpacity,0.0,1.0);if(uHasTex!=0){vec4 texS=textureGrad(uTex,uv,d1,d2);if(uAlphaMode==0&&uOpacity>=0.999&&texS.a<0.5)discard;if(uAlphaMode==2&&texS.a*uOpacity<0.5)discard;if(uAlphaMode==3)alpha*=texS.a;albL*=toLin(texS.rgb);}if(uAlphaMode==1||uAlphaMode==2)alpha=1.0;\n" +
      "if(uPattern==1){vec2 g=abs(fract(vWorldPos.xz*0.5-0.5)-0.5);float d=min(g.x,g.y),fw=max(fwidth(d),0.002);emL=toLin(uEmissive)*uGlow*(1.0-smoothstep(0.012-fw,0.012+fw,d));}\n" +
      "else if(uPattern==2){float c=mod(floor(vWorldPos.x*1.5)+floor(vWorldPos.z*1.5),2.0);albL*=mix(0.45,1.25,c);}\n" +
      "else if(uPattern==3){float n=h21(floor(vUV*24.0+vWorldPos.xz*2.0));albL*=mix(0.70,1.25,n);}\n" +
      "else if(uPattern==4){float bd=min(min(vUV.x,1.0-vUV.x),min(vUV.y,1.0-vUV.y)),fw=max(fwidth(bd),0.0015),ed=1.0-smoothstep(0.018-fw,0.018+fw,bd);vec3 emCol=toLin(uEmissive);albL=mix(albL,emCol,ed*0.35);emL=emCol*max(uGlow,1.2)*ed;}\n" +
      "float dw=uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).a:1.0;if(uHasNormalMap!=0||uHasDetailNormal!=0){vec3 mN=uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).xyz*2.0-1.0:vec3(0.0,0.0,1.0);if(uHasDetailNormal!=0)mN=normalize(vec3(mN.xy+(textureGrad(uDetailNormalMap,duv,e1,e2).xy*2.0-1.0)*dw,mN.z));mN.y=-mN.y;float mTB=max(dot(T,T),dot(B,B));if(mTB>1e-24){float iv=inversesqrt(mTB);N=normalize(mat3(T*iv,B*iv,N)*mN);}}\n" +
      "float r=uHasRoughMap!=0?textureGrad(uRoughMap,uv,d1,d2).g:uRoughness,m=clamp(uHasMetalMap!=0?textureGrad(uMetalMap,uv,d1,d2).b:uMetalness,0.0,1.0);if(uHasDetailRough!=0)r+=(textureGrad(uDetailRoughMap,duv,e1,e2).g-128.0/255.0)*(uHasNormalMap!=0?textureGrad(uNormalMap,uv,d1,d2).a:1.0);\n" +
      "//__USER_SHADER_CALL__\n" +
      "if(uAdditive!=0){__USER_SHADER_ADD__return;}\n" +
      "r=clamp(r,0.05,1.0);\n" +
      "vec3 skyL=toLin(uSkyColor),horL=toLin(uHorizonColor),gndL=horL*0.22,F0=mix(vec3(0.04),albL,m);\n" +
      "float ndv=max(dot(N,V),0.001);vec3 R=reflect(-V,N),F_ibl=fresnelSchlickRough(ndv,F0,r),kD_ibl=(vec3(1.0)-F_ibl)*(1.0-m);\n" +
      "vec3 diffEnv=mix(gndL,mix(horL,skyL,0.5*N.y+0.5),smoothstep(-0.35,0.35,N.y));\n" +
      "vec3 specEnv=mix(sampleEnv(R,skyL,horL,gndL,r),mix(horL,skyL,0.35),r*r*0.65);\n" +
      "vec3 lit=kD_ibl*albL*diffEnv*(uAmbient*2.2)+F_ibl*specEnv*(1.0-r*0.55)*max(uAmbient*2.5,0.25);\n" +
      "vec3 L=normalize(-uSunDir);float ndl=max(dot(N,L),0.0);\n" +
      "lit+=pbrDirect(N,V,L,albL,F0,r,m)*toLin(uSunColor)*(uSunIntensity*2.6)*calcShadow(ndl);\n" +
      "for(int i=0;i<16;i++){if(i>=uLightCount)break;vec3 ld=uLightPosI[i].xyz-vWorldPos;float d2=dot(ld,ld);float att=uLightPosI[i].w*2.4/(1.0+d2*0.14);vec3 pl=ld*inversesqrt(max(d2,0.0001));lit+=pbrDirect(N,V,pl,albL,F0,r,m)*toLin(uLightCol[i])*att;}\n" +
      "vec3 col=mix(lit+emL,horL,clamp(1.0-exp(-max(vCamZ,0.0)*max(uFog,0.0)),0.0,1.0));\nfragColor=vec4(col,alpha);}\n";
    const buildWorldU = (prog) => {
      const u = (n) => gl.getUniformLocation(prog, n);
      return {
        lightVP: u("uLightVP"), shadowMap: u("uShadowMap"), hasShadow: u("uHasShadow"),
        tex: u("uTex"), hasTex: u("uHasTex"),
        roughMap: u("uRoughMap"), hasRoughMap: u("uHasRoughMap"),
        metalMap: u("uMetalMap"), hasMetalMap: u("uHasMetalMap"),
        normalMap: u("uNormalMap"), hasNormalMap: u("uHasNormalMap"),
        detailNormal: u("uDetailNormalMap"), hasDetailNormal: u("uHasDetailNormal"), detailRough: u("uDetailRoughMap"), hasDetailRough: u("uHasDetailRough"),
        heightMap: u("uHeightMap"), hasHeight: u("uHasHeight"), alphaMode: u("uAlphaMode"), detailScale: u("uDetailScale"), parallax: u("uParallax"),
        emissiveMap: u("uEmissiveMap"), hasEmissiveMap: u("uHasEmissiveMap"), uvScale: u("uUVScale"),
        objPos: u("uObjPos"), objRot: u("uObjRot"), objScale: u("uObjScale"),
        camPos: u("uCamPos"), yaw: u("uYaw"), pitch: u("uPitch"), roll: u("uRoll"),
        scale: u("uScale"), near: u("uNear"), far: u("uFar"),
        baseColor: u("uBaseColor"), emissive: u("uEmissive"), glow: u("uGlow"),
        roughness: u("uRoughness"), metalness: u("uMetalness"), opacity: u("uOpacity"),
        pattern: u("uPattern"), additive: u("uAdditive"), isTorus: u("uIsTorus"), sunDir: u("uSunDir"), sunColor: u("uSunColor"),
        sunIntensity: u("uSunIntensity"), skyColor: u("uSkyColor"), horizonColor: u("uHorizonColor"),
        ambient: u("uAmbient"), fog: u("uFog"), time: u("uTime"), lightCount: u("uLightCount"),
        lightPosI: u("uLightPosI[0]"), lightCol: u("uLightCol[0]"),
      };
    };
    const buildWorldFS = (userGLSL) => {
      if (!userGLSL) {
        return baseFS.replace("//__USER_SHADER_DECL__\n", "").replace("//__USER_SHADER_CALL__\n", "").replace("__USER_SHADER_ADD__", "float fr=pow(abs(dot(N,V)),1.5);float fa=exp(-max(vCamZ,0.0)*max(uFog,0.0));fragColor=vec4((toLin(uBaseColor)+toLin(uEmissive)*max(uGlow,1.0))*fa,clamp(uOpacity,0.0,1.0)*fr);");
      }
      return baseFS.replace("//__USER_SHADER_DECL__", userGLSL).replace("//__USER_SHADER_CALL__", "bool _uDisc=false;evalUserShader(uv,N,V,uTime,albL,emL,r,m,alpha,_uDisc);if(_uDisc)discard;").replace("__USER_SHADER_ADD__", "float fa=exp(-max(vCamZ,0.0)*max(uFog,0.0));fragColor=vec4((albL+emL)*fa,clamp(alpha,0.0,1.0));");
    };
    const userShaderProgs = new Map();
    const worldStartTime = performance.now();
    const resolveWorldProg = (shaderCode) => {
      if (!shaderCode || shaderCode.startsWith("__EASE_SHADER_ERROR__:")) {
        if (shaderCode && shaderCode.startsWith("__EASE_SHADER_ERROR__:")) console.error(shaderCode);
        return { prog: worldProg, u: worldU };
      }
      let entry = userShaderProgs.get(shaderCode);
      if (entry) return entry;
      const p = linkProgram(vs, buildWorldFS(shaderCode));
      entry = p ? { prog: p, u: buildWorldU(p) } : { prog: worldProg, u: worldU };
      userShaderProgs.set(shaderCode, entry);
      return entry;
    };
    worldProg = linkProgram(vs, buildWorldFS(""));
    if (!worldProg) return false;
    worldU = buildWorldU(worldProg);
    const shVS = "#version 300 es\nlayout(location=0) in vec3 aPos;\nuniform mat4 uLightVP;\nuniform vec3 uObjPos,uObjRot,uObjScale;\nvec3 rotE(vec3 p,vec3 r){float cx=cos(r.x),sx=sin(r.x),cy=cos(r.y),sy=sin(r.y),cz=cos(r.z),sz=sin(r.z);vec3 a=vec3(p.x*cz-p.y*sz,p.x*sz+p.y*cz,p.z);vec3 b=vec3(a.x,a.y*cx-a.z*sx,a.y*sx+a.z*cx);return vec3(b.x*cy+b.z*sy,b.y,-b.x*sy+b.z*cy);}\nvoid main(){gl_Position=uLightVP*vec4(rotE(aPos*uObjScale,uObjRot)+uObjPos,1.0);}\n";
    const shFS = "#version 300 es\nprecision mediump float;\nvoid main(){}\n";
    const fsVS = "#version 300 es\nout vec2 vUV;\nvoid main(){vec2 p=vec2(gl_VertexID==1?3.0:-1.0,gl_VertexID==2?3.0:-1.0);vUV=p*0.5+0.5;gl_Position=vec4(p,0.0,1.0);}\n";
    const brFS = "#version 300 es\nprecision highp float;\nin vec2 vUV;\nuniform sampler2D uTex;\nout vec4 fragColor;\nvoid main(){vec3 c=texture(uTex,vUV).rgb;float l=max(c.r,max(c.g,c.b));fragColor=vec4(l>0.0001?c*(max(l-0.85,0.0)/l):vec3(0.0),1.0);}\n";
    const dnFS = "#version 300 es\nprecision highp float;\nin vec2 vUV;\nuniform sampler2D uTex;\nuniform vec2 uStep;\nout vec4 fragColor;\nvoid main(){vec3 c=texture(uTex,vUV).rgb*0.25;c+=(texture(uTex,vUV+vec2(-uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(-uStep.x,uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,uStep.y)).rgb)*0.1875;fragColor=vec4(c,1.0);}\n";
    const upFS = "#version 300 es\nprecision highp float;\nin vec2 vUV;\nuniform sampler2D uTex;\nuniform vec2 uStep;\nout vec4 fragColor;\nvoid main(){vec3 c=texture(uTex,vUV).rgb*4.0;c+=(texture(uTex,vUV+vec2(-uStep.x,0.0)).rgb+texture(uTex,vUV+vec2(uStep.x,0.0)).rgb+texture(uTex,vUV+vec2(0.0,-uStep.y)).rgb+texture(uTex,vUV+vec2(0.0,uStep.y)).rgb)*2.0;c+=texture(uTex,vUV+vec2(-uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,-uStep.y)).rgb+texture(uTex,vUV+vec2(-uStep.x,uStep.y)).rgb+texture(uTex,vUV+vec2(uStep.x,uStep.y)).rgb;fragColor=vec4(c/16.0,1.0);}\n";
    const coFS = "#version 300 es\nprecision highp float;\nin vec2 vUV;\nuniform sampler2D uSceneTex,uBloomTex;\nuniform float uBloomStrength,uExposure;\nuniform int uTonemap;\nout vec4 fragColor;\nvec3 acesTone(vec3 x){return clamp((x*(2.51*x+0.03))/(x*(2.43*x+0.59)+0.14),0.0,1.0);}\nvoid main(){vec3 hdr=texture(uSceneTex,vUV).rgb+texture(uBloomTex,vUV).rgb*max(uBloomStrength,0.0);hdr*=max(uExposure,0.05);vec3 mapped=uTonemap==1?acesTone(hdr):clamp(hdr,0.0,1.0);fragColor=vec4(pow(max(mapped,vec3(0.0)),vec3(1.0/2.2)),1.0);}\n";
    const extFloat = gl.getExtension("EXT_color_buffer_float");
    const shFBO = gl.createFramebuffer(), shTex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, shTex);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.DEPTH_COMPONENT24, 2048, 2048, 0, gl.DEPTH_COMPONENT, gl.UNSIGNED_INT, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, shFBO);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.TEXTURE_2D, shTex, 0);
    gl.drawBuffers([gl.NONE]); gl.readBuffer(gl.NONE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    const shProg = linkProgram(shVS, shFS), brProg = linkProgram(fsVS, brFS), dnProg = linkProgram(fsVS, dnFS), upProg = linkProgram(fsVS, upFS), coProg = linkProgram(fsVS, coFS);
    worldPost = {
      extFloat, shFBO, shTex, shProg, brProg, dnProg, upProg, coProg, fsVAO: gl.createVertexArray(),
      hdrFBO: null, hdrTex: null, hdrRBO: null, blFBO: [null, null, null, null], blTex: [null, null, null, null], blW: [1,1,1,1], blH: [1,1,1,1], w: 0, h: 0,
      shU: { lv: gl.getUniformLocation(shProg, "uLightVP"), p: gl.getUniformLocation(shProg, "uObjPos"), r: gl.getUniformLocation(shProg, "uObjRot"), s: gl.getUniformLocation(shProg, "uObjScale") },
      brT: gl.getUniformLocation(brProg, "uTex"),
      dnT: gl.getUniformLocation(dnProg, "uTex"), dnS: gl.getUniformLocation(dnProg, "uStep"),
      upT: gl.getUniformLocation(upProg, "uTex"), upS: gl.getUniformLocation(upProg, "uStep"),
      coSc: gl.getUniformLocation(coProg, "uSceneTex"), coBl: gl.getUniformLocation(coProg, "uBloomTex"),
      coBs: gl.getUniformLocation(coProg, "uBloomStrength"), coEx: gl.getUniformLocation(coProg, "uExposure"), coTm: gl.getUniformLocation(coProg, "uTonemap"),
    };
    const up = (kind, data) => {
      const vao = gl.createVertexArray();
      const vbo = gl.createBuffer();
      gl.bindVertexArray(vao);
      gl.bindBuffer(gl.ARRAY_BUFFER, vbo);
      gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
      gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 32, 0);
      gl.enableVertexAttribArray(1); gl.vertexAttribPointer(1, 3, gl.FLOAT, false, 32, 12);
      gl.enableVertexAttribArray(2); gl.vertexAttribPointer(2, 2, gl.FLOAT, false, 32, 24);
      worldPrims[kind] = { vao, count: data.length / 8 };
    };
    up(1, buildUnitBoxJS());
    up(2, buildUnitSphereJS(24, 14));
    up(3, buildUnitCylinderJS(24));
    up(4, buildUnitCapsuleJS(24, 8));
    up(5, buildUnitTorusJS(32, 16));
    gl.bindVertexArray(null);
    return true;
  }

  function compileShader(type, src) {
    const sh = gl.createShader(type);
    gl.shaderSource(sh, src);
    gl.compileShader(sh);
    if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
      console.error("WebGL2 shader error:", gl.getShaderInfoLog(sh));
      gl.deleteShader(sh);
      return null;
    }
    return sh;
  }

  function linkProgram(vsSrc, fsSrc) {
    const vs = compileShader(gl.VERTEX_SHADER, vsSrc);
    const fs = compileShader(gl.FRAGMENT_SHADER, fsSrc);
    if (!vs || !fs) return null;
    const prog = gl.createProgram();
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    gl.deleteShader(vs);
    gl.deleteShader(fs);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) {
      console.error("WebGL2 link error:", gl.getProgramInfoLog(prog));
      gl.deleteProgram(prog);
      return null;
    }
    return prog;
  }

  function ensureBlitPipeline() {
    if (blitProg) return true;
    const vs = "#version 300 es\n" +
      "out vec2 vUV;\n" +
      "void main() {\n" +
      "  vec2 pos = vec2((gl_VertexID == 1) ? 3.0 : -1.0, (gl_VertexID == 2) ? 3.0 : -1.0);\n" +
      "  vUV = pos * 0.5 + 0.5;\n" +
      "  gl_Position = vec4(pos, 0.0, 1.0);\n" +
      "}\n";
    const fs = "#version 300 es\n" +
      "precision mediump float;\n" +
      "in vec2 vUV;\n" +
      "uniform sampler2D uTex;\n" +
      "out vec4 outColor;\n" +
      "void main() {\n" +
      "  outColor = texture(uTex, vec2(vUV.x, 1.0 - vUV.y));\n" +
      "}\n";
    blitProg = linkProgram(vs, fs);
    if (!blitProg) return false;
    blitVAO = gl.createVertexArray();
    blitTex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, blitTex);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    return true;
  }

  const NOTE_SEMITONES = { C: 0, D: 2, E: 4, F: 5, G: 7, A: 9, B: 11 };

  function parseNoteToken(tok) {
    const slash = tok.indexOf("/");
    if (slash <= 0 || slash >= tok.length - 1) return null;
    const pitch = tok.slice(0, slash);
    const len = parseFloat(tok.slice(slash + 1));
    if (!Number.isFinite(len) || len <= 0) return null;
    if (pitch === "REST") return { rest: true, freq: 0, len };
    if (pitch.length !== 2 && pitch.length !== 3) return null;
    const base = NOTE_SEMITONES[pitch[0]];
    if (base === undefined) return null;
    let acc = 0;
    let octCh = pitch[1];
    if (pitch.length === 3) {
      if (pitch[1] === "#") acc = 1;
      else if (pitch[1] === "b") acc = -1;
      else return null;
      octCh = pitch[2];
    }
    const oct = octCh.charCodeAt(0) - 48;
    if (oct < 0 || oct > 8) return null;
    const midi = (oct + 1) * 12 + base + acc;
    const freq = 440 * Math.pow(2, (midi - 69) / 12);
    return { rest: false, freq, len };
  }

  function scheduleMelody(actx, spec, startTime, trackBgm) {
    const gainVal = Math.max(0, Math.min(100, spec.volume)) / 100 * 0.25;
    let t = startTime;
    const beatSec = 60 / (spec.bpm > 0 ? spec.bpm : 120);
    for (const n of spec.notes) {
      const dur = beatSec * (4 / n.len);
      if (!n.rest && gainVal > 0) {
        const osc = actx.createOscillator();
        const gain = actx.createGain();
        osc.type = spec.wave || "triangle";
        osc.frequency.setValueAtTime(n.freq, t);
        const fade = Math.min(0.008, dur * 0.4);
        gain.gain.setValueAtTime(0.0001, t);
        gain.gain.linearRampToValueAtTime(gainVal, t + fade);
        gain.gain.setValueAtTime(gainVal, Math.max(t + fade, t + dur - fade));
        gain.gain.linearRampToValueAtTime(0.0001, t + dur);
        osc.connect(gain);
        gain.connect(actx.destination);
        osc.start(t);
        osc.stop(t + dur + 0.01);
        if (trackBgm) bgmNodes.push(osc);
      }
      t += dur;
    }
    return t - startTime;
  }

  function stopBGM() {
    activeBGM = null;
    if (bgmTimer !== null) {
      clearTimeout(bgmTimer);
      bgmTimer = null;
    }
    for (const osc of bgmNodes) {
      try { osc.stop(); } catch (_) {}
      try { osc.disconnect(); } catch (_) {}
    }
    bgmNodes = [];
  }

  function startBGMLoop(spec) {
    const actx = ensureAudioCtx();
    if (!actx || actx.state === "suspended" || stopped) return;
    if (bgmTimer !== null) {
      clearTimeout(bgmTimer);
      bgmTimer = null;
    }
    const scheduleCycle = (startAt) => {
      if (activeBGM !== spec || stopped) return;
      bgmNodes = bgmNodes.filter((n) => n.playbackState !== "finished");
      const totalDur = scheduleMelody(actx, spec, startAt, true);
      if (totalDur <= 0) return;
      const delayMs = Math.max(20, (startAt + totalDur - actx.currentTime - 0.05) * 1000);
      bgmTimer = setTimeout(() => scheduleCycle(startAt + totalDur), delayMs);
    };
    scheduleCycle(actx.currentTime + 0.02);
  }

  function renderShapeOp(dv, off, dbgShapes) {
    const op = dv.getUint8(off); off += 1;
    if (op === 1) { // circle
      const x = dv.getFloat64(off, true); off += 8;
      const y = dv.getFloat64(off, true); off += 8;
      const size = dv.getFloat64(off, true); off += 8;
      const stroke = dv.getFloat64(off, true); off += 8;
      const filled = dv.getUint8(off); off += 1;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      a = a > 0 ? Math.min(a, 1) : 0;
      const col = resolveColor(readStr(cp, cl));
      ctx.globalAlpha = a;
      if (add) ctx.globalCompositeOperation = "lighter";
      ctx.beginPath();
      ctx.arc(x, y, size, 0, Math.PI * 2);
      if (filled) { ctx.fillStyle = col; ctx.fill(); }
      else { ctx.strokeStyle = col; ctx.lineWidth = stroke; ctx.stroke(); }
      ctx.globalAlpha = 1;
      ctx.globalCompositeOperation = "source-over";
      if (dbgShapes) dbgShapes.push({ type: "circle", x, y, size, color: col, style: filled ? "solid" : "outline", alpha: a, blend: add ? "add" : "normal" });
    } else if (op === 2) { // box
      const x = dv.getFloat64(off, true); off += 8;
      const y = dv.getFloat64(off, true); off += 8;
      const w = dv.getFloat64(off, true); off += 8;
      const h = dv.getFloat64(off, true); off += 8;
      const stroke = dv.getFloat64(off, true); off += 8;
      const filled = dv.getUint8(off); off += 1;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      a = a > 0 ? Math.min(a, 1) : 0;
      const col = resolveColor(readStr(cp, cl));
      ctx.globalAlpha = a;
      if (add) ctx.globalCompositeOperation = "lighter";
      if (filled) { ctx.fillStyle = col; ctx.fillRect(x, y, w, h); }
      else { ctx.strokeStyle = col; ctx.lineWidth = stroke; ctx.strokeRect(x, y, w, h); }
      ctx.globalAlpha = 1;
      ctx.globalCompositeOperation = "source-over";
      if (dbgShapes) dbgShapes.push({ type: "box", x, y, w, h, color: col, style: filled ? "solid" : "outline", alpha: a, blend: add ? "add" : "normal" });
    } else if (op === 3) { // line
      const x1 = dv.getFloat64(off, true); off += 8;
      const y1 = dv.getFloat64(off, true); off += 8;
      const x2 = dv.getFloat64(off, true); off += 8;
      const y2 = dv.getFloat64(off, true); off += 8;
      const w = dv.getFloat64(off, true); off += 8;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      a = a > 0 ? Math.min(a, 1) : 0;
      const col = resolveColor(readStr(cp, cl));
      ctx.globalAlpha = a;
      if (add) ctx.globalCompositeOperation = "lighter";
      ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2);
      ctx.strokeStyle = col; ctx.lineWidth = w; ctx.stroke();
      ctx.globalAlpha = 1;
      ctx.globalCompositeOperation = "source-over";
      if (dbgShapes) dbgShapes.push({ type: "line", x1, y1, x2, y2, color: col, alpha: a, blend: add ? "add" : "normal" });
    } else if (op === 4) { // triangle
      const x1 = dv.getFloat64(off, true); off += 8;
      const y1 = dv.getFloat64(off, true); off += 8;
      const x2 = dv.getFloat64(off, true); off += 8;
      const y2 = dv.getFloat64(off, true); off += 8;
      const x3 = dv.getFloat64(off, true); off += 8;
      const y3 = dv.getFloat64(off, true); off += 8;
      const stroke = dv.getFloat64(off, true); off += 8;
      const filled = dv.getUint8(off); off += 1;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      a = a > 0 ? Math.min(a, 1) : 0;
      const col = resolveColor(readStr(cp, cl));
      ctx.globalAlpha = a;
      if (add) ctx.globalCompositeOperation = "lighter";
      ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.lineTo(x3, y3); ctx.closePath();
      if (filled) { ctx.fillStyle = col; ctx.fill(); }
      else { ctx.strokeStyle = col; ctx.lineWidth = stroke; ctx.stroke(); }
      ctx.globalAlpha = 1;
      ctx.globalCompositeOperation = "source-over";
      if (dbgShapes) dbgShapes.push({ type: "triangle", x1, y1, x2, y2, x3, y3, color: col, alpha: a, blend: add ? "add" : "normal" });
    } else if (op === 5) { // label
      const x = dv.getFloat64(off, true); off += 8;
      const y = dv.getFloat64(off, true); off += 8;
      const size = dv.getFloat64(off, true); off += 8;
      const tp = dv.getUint32(off, true); off += 4;
      const tl = dv.getUint32(off, true); off += 4;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      const fontId = dv.getUint8(off); off += 1;
      const cssFont = fontId === 1 ? "sans-serif" : (fontId === 2 ? "serif" : "monospace");
      const text = readStr(tp, tl);
      const col = resolveColor(readStr(cp, cl));
      ctx.fillStyle = col;
      ctx.font = size + "px " + cssFont;
      ctx.textBaseline = "top";
      ctx.fillText(text, x, y);
      if (dbgShapes) dbgShapes.push({ type: "label", x, y, size, content: text, color: col, font: fontId === 1 ? "sans" : (fontId === 2 ? "serif" : "mono") });
    } else if (op === 6) { // sprite: 4xf32 + u32 + 2xu16 + f32 + u8 = 29 bytes
      const x = dv.getFloat32(off, true); off += 4;
      const y = dv.getFloat32(off, true); off += 4;
      const w = dv.getFloat32(off, true); off += 4;
      const h = dv.getFloat32(off, true); off += 4;
      const texId = dv.getUint32(off, true); off += 4;
      let frame = dv.getUint16(off, true); off += 2;
      let frames = dv.getUint16(off, true); off += 2;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      a = a > 0 ? Math.min(a, 1) : 0;
      if (frames < 1) frames = 1;
      if (frame < 1) frame = 1;
      if (frame > frames) frame = frames;
      const entry = userTexImages.get(texId);
      if (entry && entry.src && w > 0 && h > 0 && a > 0) {
        const sw = entry.w / frames;
        const sx = (frame - 1) * sw;
        ctx.globalAlpha = a;
        if (add) ctx.globalCompositeOperation = "lighter";
        ctx.drawImage(entry.src, sx, 0, sw, entry.h, x, y, w, h);
        ctx.globalAlpha = 1;
        ctx.globalCompositeOperation = "source-over";
      }
      if (dbgShapes) dbgShapes.push({ type: "sprite", x, y, w, h, texture: texId, frame, frames, alpha: a, blend: add ? "add" : "normal" });
    } else if (op === 7) { // polygon
      const stroke = dv.getFloat64(off, true); off += 8;
      const filled = dv.getUint8(off); off += 1;
      const cp = dv.getUint32(off, true); off += 4;
      const cl = dv.getUint32(off, true); off += 4;
      let a = dv.getFloat32(off, true); off += 4;
      const add = dv.getUint8(off) === 1; off += 1;
      const cnt = dv.getUint32(off, true); off += 4;
      const pts = [];
      for (let i = 0; i < cnt; i++) {
        pts.push([dv.getFloat64(off, true), dv.getFloat64(off + 8, true)]);
        off += 16;
      }
      a = a > 0 ? Math.min(a, 1) : 0;
      const col = resolveColor(readStr(cp, cl));
      if (pts.length >= 2) {
        ctx.globalAlpha = a;
        if (add) ctx.globalCompositeOperation = "lighter";
        ctx.beginPath();
        ctx.moveTo(pts[0][0], pts[0][1]);
        for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i][0], pts[i][1]);
        ctx.closePath();
        if (filled) { ctx.fillStyle = col; ctx.fill(); }
        else { ctx.strokeStyle = col; ctx.lineWidth = stroke; ctx.stroke(); }
        ctx.globalAlpha = 1;
        ctx.globalCompositeOperation = "source-over";
      }
      if (dbgShapes) dbgShapes.push({ type: "polygon", count: cnt, color: col, style: filled ? "solid" : "outline", alpha: a, blend: add ? "add" : "normal" });
    }
    return off;
  }

  const SUN_LEN = Math.hypot(0.45, 0.80, 0.35);
  const SUN_X = 0.45 / SUN_LEN;
  const SUN_Y = 0.80 / SUN_LEN;
  const SUN_Z = 0.35 / SUN_LEN;

  const env = {
    log(ptr, len) {
      const msg = readStr(ptr, len);
      console.log(msg);
      if (debugMode && consoleEl) consoleEl.textContent += msg + "\n";
    },
    panic(ptr, len) {
      stopped = true;
      const msg = readStr(ptr, len);
      console.error("Ease Panic:", msg);
      if (errEl) errEl.textContent = "RuntimeError: " + msg;
    },
    open_screen(w, h, titlePtr, titleLen, fps, cursorLocked) {
      if (canvas) {
        canvas.width = w;
        canvas.height = h;
      }
      if (glCanvas) {
        glCanvas.width = w;
        glCanvas.height = h;
      }
      if (gl) {
        gl.viewport(0, 0, w, h);
      }
      document.title = readStr(titlePtr, titleLen) || "Ease App";
      targetFps = (typeof fps === "number" && fps > 0) ? fps : 60;
    },
    clear_screen(bgPtr, bgLen) {
      if (!wasmMemory) return;
      const bgStr = readStr(bgPtr, bgLen);
      if (gl) {
        const [r, g, b] = resolveColorRGB(bgStr);
        gl.clearColor(r, g, b, 1.0);
        gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
        if (ctx) ctx.clearRect(0, 0, canvas.width, canvas.height);
      } else if (ctx) {
        ctx.fillStyle = resolveColor(bgStr);
        ctx.fillRect(0, 0, canvas.width, canvas.height);
      }
    },
    blit_grid(dataPtr, w, h) {
      if (!wasmMemory || w <= 0 || h <= 0) return;
      const total = w * h;
      if (!blitRGBA || blitW !== w || blitH !== h) {
        blitRGBA = new Uint8Array(total * 4);
        blitW = w;
        blitH = h;
        if (gl && ensureBlitPipeline()) {
          gl.bindTexture(gl.TEXTURE_2D, blitTex);
          gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
        } else if (ctx) {
          fallbackBlitCanvas = document.createElement("canvas");
          fallbackBlitCanvas.width = w;
          fallbackBlitCanvas.height = h;
          fallbackBlitCtx = fallbackBlitCanvas.getContext("2d");
          fallbackBlitImg = fallbackBlitCtx.createImageData(w, h);
        }
      }
      const vals = new Float64Array(wasmMemory.buffer, dataPtr >>> 0, total);
      unpackBlitRGB(vals, blitRGBA);

      if (gl && ensureBlitPipeline()) {
        gl.viewport(0, 0, glCanvas.width, glCanvas.height);
        gl.disable(gl.DEPTH_TEST);
        gl.disable(gl.CULL_FACE);
        gl.useProgram(blitProg);
        gl.bindVertexArray(blitVAO);
        gl.activeTexture(gl.TEXTURE0);
        gl.bindTexture(gl.TEXTURE_2D, blitTex);
        gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, blitRGBA);
        gl.drawArrays(gl.TRIANGLES, 0, 3);
      } else if (ctx && fallbackBlitCtx && fallbackBlitImg) {
        fallbackBlitImg.data.set(blitRGBA);
        fallbackBlitCtx.putImageData(fallbackBlitImg, 0, 0);
        ctx.imageSmoothingEnabled = true;
        ctx.drawImage(fallbackBlitCanvas, 0, 0, canvas.width, canvas.height);
      }
    },
    upload_texture(dataPtr, width, height) {
      if (!wasmMemory || width <= 0 || height <= 0) return 0;
      const total = width * height;
      const f64 = new Float64Array(wasmMemory.buffer, dataPtr >>> 0, total);
      const rgba = new Uint8Array(total * 4);
      unpackBlitRGB(f64, rgba, total);
      nextUserTexHandle += 1;
      const handle = nextUserTexHandle;
      if (typeof document !== "undefined") {
        const oc = document.createElement("canvas");
        oc.width = width; oc.height = height;
        const octx = oc.getContext("2d");
        if (octx) {
          const img = octx.createImageData(width, height);
          img.data.set(rgba);
          octx.putImageData(img, 0, 0);
          userTexImages.set(handle, { w: width, h: height, src: oc });
        }
      }
      if (gl) {
        const tex = gl.createTexture();
        if (tex) {
          gl.bindTexture(gl.TEXTURE_2D, tex);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.REPEAT);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
          gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, width, height, 0, gl.RGBA, gl.UNSIGNED_BYTE, rgba);
          gl.generateMipmap(gl.TEXTURE_2D);
          userTextures.set(handle, tex);
        }
      }
      return handle;
    },
    upload_rgba(dataPtr, width, height) {
      if (!wasmMemory || width <= 0 || height <= 0) return 0;
      const total = width * height * 4;
      const rgba = new Uint8Array(wasmMemory.buffer, dataPtr >>> 0, total).slice();
      nextUserTexHandle += 1;
      const handle = nextUserTexHandle;
      if (typeof document !== "undefined") {
        const oc = document.createElement("canvas");
        oc.width = width; oc.height = height;
        const octx = oc.getContext("2d");
        if (octx) {
          const img = octx.createImageData(width, height);
          img.data.set(rgba);
          octx.putImageData(img, 0, 0);
          userTexImages.set(handle, { w: width, h: height, src: oc });
        }
      }
      if (gl) {
        const tex = gl.createTexture();
        if (tex) {
          gl.bindTexture(gl.TEXTURE_2D, tex);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.REPEAT);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
          gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
          gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, width, height, 0, gl.RGBA, gl.UNSIGNED_BYTE, rgba);
          gl.generateMipmap(gl.TEXTURE_2D);
          userTextures.set(handle, tex);
        }
      }
      return handle;
    },
    upload_image_bytes(dataPtr, count) {
      if (!wasmMemory || count <= 0) return 0;
      const f64 = new Float64Array(wasmMemory.buffer, dataPtr >>> 0, count);
      const bytes = new Uint8Array(count);
      for (let i = 0; i < count; i++) {
        const v = f64[i];
        if (!Number.isFinite(v) || v < 0 || v > 255) return 0;
        bytes[i] = v | 0;
      }
      let mime = "";
      if (bytes.length >= 8 && bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4E && bytes[3] === 0x47) {
        mime = "image/png";
      } else if (bytes.length >= 3 && bytes[0] === 0xFF && bytes[1] === 0xD8 && bytes[2] === 0xFF) {
        mime = "image/jpeg";
      } else {
        return 0;
      }
      nextUserTexHandle += 1;
      const handle = nextUserTexHandle;
      if (typeof createImageBitmap === "function" && typeof Blob === "function") {
        createImageBitmap(new Blob([bytes], { type: mime })).then((bmp) => {
          userTexImages.set(handle, { w: bmp.width, h: bmp.height, src: bmp });
          if (gl) {
            const tex = gl.createTexture();
            if (tex) {
              gl.bindTexture(gl.TEXTURE_2D, tex);
              gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
              gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.REPEAT);
              gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
              gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
              gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, bmp);
              gl.generateMipmap(gl.TEXTURE_2D);
              userTextures.set(handle, tex);
            }
          }
        }).catch(() => {});
      }
      return handle;
    },
    export_glb(bufPtr, bufLen, pathPtr, pathLen) {
      return 0;
    },
    export_png(dataPtr, wh, pathText) {
      return 0;
    },
    render_world(bufPtr, bufLen) {
      if (!wasmMemory || bufLen < 100) return;
      if (!gl || !ensureWorldPipeline()) {
        if (!warnedNoWebGLWorld) {
          warnedNoWebGLWorld = true;
          console.warn("screen:render requires WebGL2; skipping 3D world on Canvas 2D fallback.");
        }
        return;
      }
      const dv = new DataView(wasmMemory.buffer, bufPtr >>> 0, bufLen >>> 0);
      const w = decodeRenderWorld(dv, readStr);
      if (!w || w.props.length === 0) return;
      const fov = (w.cam.fov > 1 && w.cam.fov < 179) ? w.cam.fov : 70;
      const fbW = glCanvas.width || 1, fbH = glCanvas.height || 1;
      const scaleY = 1.0 / Math.tan((fov * Math.PI / 180) * 0.5);
      const scaleX = scaleY * (fbH / fbW);
      const sc = resolveColorRGB(w.sun.color), sky = resolveColorRGB(w.env.sky), hor = resolveColorRGB(w.env.horizon);
      const lightVP = buildLightVPJS(w.sun.dir, [w.cam.x, w.cam.y, w.cam.z], w.props);
      let hasShadow = 0;
      if (w.sun.shadows !== 0 && w.sun.intensity > 0 && worldPost && worldPost.shFBO && worldPost.shProg) {
        hasShadow = 1;
        gl.bindFramebuffer(gl.FRAMEBUFFER, worldPost.shFBO);
        gl.viewport(0, 0, 2048, 2048);
        gl.enable(gl.DEPTH_TEST); gl.depthFunc(gl.LESS); gl.disable(gl.BLEND); gl.disable(gl.CULL_FACE);
        gl.clear(gl.DEPTH_BUFFER_BIT);
        gl.useProgram(worldPost.shProg);
        gl.uniformMatrix4fv(worldPost.shU.lv, false, lightVP);
        for (const p of w.props) {
          if (p.blend || blended(p)) continue;
          const res = resolveWorldPropMeshJS(p); if (!res) continue;
          const pm = res.pm;
          const [sx, sy, sz] = res.scale;
          gl.uniform3f(worldPost.shU.p, p.pos[0], p.pos[1], p.pos[2]);
          gl.uniform3f(worldPost.shU.r, p.rot[0], p.rot[1], p.rot[2]);
          gl.uniform3f(worldPost.shU.s, sx, sy, sz);
          gl.bindVertexArray(pm.vao); gl.drawArrays(gl.TRIANGLES, 0, pm.count);
        }
        gl.bindFramebuffer(gl.FRAMEBUFFER, null);
      }
      const useHDR = ensureWorldPostFBOs(fbW, fbH);
      if (useHDR) {
        gl.bindFramebuffer(gl.FRAMEBUFFER, worldPost.hdrFBO);
        gl.clearColor(Math.pow(hor[0], 2.2), Math.pow(hor[1], 2.2), Math.pow(hor[2], 2.2), 1.0);
        gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
      }
      gl.viewport(0, 0, fbW, fbH);
      gl.enable(gl.DEPTH_TEST); gl.depthFunc(gl.LESS); gl.disable(gl.CULL_FACE);
      const elapsed = (performance.now() - worldStartTime) * 0.001;
      const bindFrameU = (wu) => {
        gl.uniformMatrix4fv(wu.lightVP, false, lightVP);
        if (hasShadow) {
          gl.activeTexture(gl.TEXTURE2); gl.bindTexture(gl.TEXTURE_2D, worldPost.shTex);
          gl.uniform1i(wu.shadowMap, 2); gl.activeTexture(gl.TEXTURE0);
        }
        gl.uniform1i(wu.hasShadow, hasShadow);
        gl.uniform3f(wu.camPos, w.cam.x, w.cam.y, w.cam.z);
        gl.uniform2f(wu.yaw, Math.cos(w.cam.yaw), Math.sin(w.cam.yaw));
        gl.uniform2f(wu.pitch, Math.cos(w.cam.pitch), Math.sin(w.cam.pitch));
        gl.uniform2f(wu.roll, Math.cos(w.cam.roll), Math.sin(w.cam.roll));
        gl.uniform2f(wu.scale, scaleX, scaleY);
        gl.uniform1f(wu.near, 0.15); gl.uniform1f(wu.far, 1000.0);
        gl.uniform3f(wu.sunDir, w.sun.dir[0], w.sun.dir[1], w.sun.dir[2]);
        gl.uniform3f(wu.sunColor, sc[0], sc[1], sc[2]);
        gl.uniform1f(wu.sunIntensity, w.sun.intensity);
        gl.uniform3f(wu.skyColor, sky[0], sky[1], sky[2]);
        gl.uniform3f(wu.horizonColor, hor[0], hor[1], hor[2]);
        gl.uniform1f(wu.ambient, w.env.ambient);
        gl.uniform1f(wu.fog, w.env.fog);
        gl.uniform1f(wu.time, elapsed);
        const lc = Math.min(w.lights.length, 16);
        gl.uniform1i(wu.lightCount, lc);
        if (lc > 0) {
          const lp = new Float32Array(lc * 4), lcol = new Float32Array(lc * 3);
          for (let i = 0; i < lc; i++) {
            const l = w.lights[i], lr = resolveColorRGB(l.color);
            lp[i*4]=l.pos[0]; lp[i*4+1]=l.pos[1]; lp[i*4+2]=l.pos[2]; lp[i*4+3]=l.intensity;
            lcol[i*3]=lr[0]; lcol[i*3+1]=lr[1]; lcol[i*3+2]=lr[2];
          }
          gl.uniform4fv(wu.lightPosI, lp);
          gl.uniform3fv(wu.lightCol, lcol);
        }
      };
      let activeWorldProg = null;
      const boundFrameProgs = new Set();
      const drawProp = (p) => {
        const res = resolveWorldPropMeshJS(p);
        if (!res) return;
        const { prog, u: wu } = resolveWorldProg(p.shader);
        if (prog !== activeWorldProg) {
          gl.useProgram(prog);
          activeWorldProg = prog;
        }
        if (!boundFrameProgs.has(prog)) {
          bindFrameU(wu);
          boundFrameProgs.add(prog);
        }
        const pm = res.pm;
        const [sx, sy, sz] = res.scale;
        const bc = resolveColorRGB(p.color), ec = resolveColorRGB(p.emissive);
        gl.uniform3f(wu.objPos, p.pos[0], p.pos[1], p.pos[2]);
        gl.uniform3f(wu.objRot, p.rot[0], p.rot[1], p.rot[2]);
        gl.uniform3f(wu.objScale, sx, sy, sz);
        gl.uniform3f(wu.baseColor, bc[0], bc[1], bc[2]);
        gl.uniform3f(wu.emissive, ec[0], ec[1], ec[2]);
        gl.uniform1f(wu.roughness, p.roughness);
        gl.uniform1f(wu.metalness, p.metalness);
        gl.uniform1f(wu.glow, p.glow);
        gl.uniform1f(wu.opacity, p.opacity);
        gl.uniform1i(wu.pattern, p.pattern);
        gl.uniform1i(wu.additive, p.blend ? 1 : 0);
        gl.uniform1i(wu.isTorus, p.meshKind === 5 ? 1 : 0);
        const bindSlot = (h, unit, texU, hasU) => {
          const utex = h > 0 ? userTextures.get(h) : null;
          if (utex) {
            gl.activeTexture(gl.TEXTURE0 + unit);
            gl.bindTexture(gl.TEXTURE_2D, utex);
            gl.uniform1i(texU, unit);
            gl.uniform1i(hasU, 1);
          } else {
            gl.uniform1i(hasU, 0);
          }
        };
        const uvs = p.uvScale || [1, 1];
        gl.uniform2f(wu.uvScale, (uvs[0] === 0 && uvs[1] === 0) ? 1 : uvs[0], (uvs[0] === 0 && uvs[1] === 0) ? 1 : uvs[1]);
        bindSlot(p.texture, 0, wu.tex, wu.hasTex);
        bindSlot(p.roughnessMap, 3, wu.roughMap, wu.hasRoughMap);
        bindSlot(p.metalnessMap, 4, wu.metalMap, wu.hasMetalMap);
        bindSlot(p.normalMap, 5, wu.normalMap, wu.hasNormalMap);
        bindSlot(p.emissiveMap, 6, wu.emissiveMap, wu.hasEmissiveMap);
        bindSlot(p.detailNormalMap, 7, wu.detailNormal, wu.hasDetailNormal);
        bindSlot(p.detailRoughnessMap, 8, wu.detailRough, wu.hasDetailRough);
        bindSlot(p.heightMap, 9, wu.heightMap, wu.hasHeight);
        gl.uniform1i(wu.alphaMode, p.alphaMode);
        gl.uniform1f(wu.detailScale, p.detailScale);
        gl.uniform1f(wu.parallax, p.parallaxDepth);
        gl.bindVertexArray(pm.vao);
        gl.drawArrays(gl.TRIANGLES, 0, pm.count);
      };
      gl.disable(gl.BLEND);
      for (const p of w.props) if (!p.blend && !blended(p)) drawProp(p);
      gl.enable(gl.BLEND); gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA); gl.depthMask(false);
      for (const p of w.props) if (!p.blend && blended(p) && p.opacity > 0.001) drawProp(p);
      gl.blendFunc(gl.SRC_ALPHA, gl.ONE);
      for (const p of w.props) if (p.blend && p.opacity > 0.001) drawProp(p);
      gl.depthMask(true);
      if (useHDR) {
        gl.disable(gl.DEPTH_TEST); gl.disable(gl.BLEND); gl.bindVertexArray(worldPost.fsVAO);
        if (w.env.bloom > 0) {
          gl.viewport(0, 0, worldPost.blW[0], worldPost.blH[0]);
          gl.bindFramebuffer(gl.FRAMEBUFFER, worldPost.blFBO[0]);
          gl.useProgram(worldPost.brProg);
          gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, worldPost.hdrTex);
          gl.uniform1i(worldPost.brT, 0); gl.drawArrays(gl.TRIANGLES, 0, 3);
          gl.useProgram(worldPost.dnProg); gl.uniform1i(worldPost.dnT, 0);
          for (let i = 1; i < 4; i++) {
            gl.viewport(0, 0, worldPost.blW[i], worldPost.blH[i]);
            gl.bindFramebuffer(gl.FRAMEBUFFER, worldPost.blFBO[i]);
            gl.bindTexture(gl.TEXTURE_2D, worldPost.blTex[i - 1]);
            gl.uniform2f(worldPost.dnS, 0.5 / worldPost.blW[i - 1], 0.5 / worldPost.blH[i - 1]);
            gl.drawArrays(gl.TRIANGLES, 0, 3);
          }
          gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE);
          gl.useProgram(worldPost.upProg); gl.uniform1i(worldPost.upT, 0);
          for (let i = 2; i >= 0; i--) {
            gl.viewport(0, 0, worldPost.blW[i], worldPost.blH[i]);
            gl.bindFramebuffer(gl.FRAMEBUFFER, worldPost.blFBO[i]);
            gl.bindTexture(gl.TEXTURE_2D, worldPost.blTex[i + 1]);
            gl.uniform2f(worldPost.upS, 1.0 / worldPost.blW[i + 1], 1.0 / worldPost.blH[i + 1]);
            gl.drawArrays(gl.TRIANGLES, 0, 3);
          }
          gl.disable(gl.BLEND);
        }
        gl.bindFramebuffer(gl.FRAMEBUFFER, null);
        gl.viewport(0, 0, fbW, fbH);
        gl.useProgram(worldPost.coProg);
        gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, worldPost.hdrTex); gl.uniform1i(worldPost.coSc, 0);
        gl.activeTexture(gl.TEXTURE1); gl.bindTexture(gl.TEXTURE_2D, worldPost.blTex[0]); gl.uniform1i(worldPost.coBl, 1);
        gl.uniform1f(worldPost.coBs, Math.max(w.env.bloom, 0));
        gl.uniform1f(worldPost.coEx, w.env.exposure);
        gl.uniform1i(worldPost.coTm, w.env.tonemap);
        gl.drawArrays(gl.TRIANGLES, 0, 3);
        gl.activeTexture(gl.TEXTURE0);
      }
      gl.bindVertexArray(null);
    },
    draw_shape(ptr, len) {
      if (!wasmMemory || !ctx) return;
      const dv = new DataView(wasmMemory.buffer, ptr >>> 0, len >>> 0);
      renderShapeOp(dv, 0, null);
    },
    poll_event(outPtr) {
      if (!wasmMemory) return 0;
      const dv = new DataView(wasmMemory.buffer, outPtr >>> 0, 32);
      if (eventQueue.length === 0) {
        dv.setUint8(0, 0);
        dv.setUint8(1, mouseDown);
        dv.setFloat64(8, lastMouseX, true);
        dv.setFloat64(16, lastMouseY, true);
        return 0;
      }
      const ev = eventQueue.shift();
      dv.setUint8(0, ev.kind);
      dv.setUint8(1, mouseDown);
      dv.setFloat64(8, (ev.kind === 3 || ev.kind === 4) ? (ev.x || 0) : lastMouseX, true);
      dv.setFloat64(16, (ev.kind === 3 || ev.kind === 4) ? (ev.y || 0) : lastMouseY, true);
      if (ev.key && wasmExports && wasmExports.ease_alloc) {
        const bytes = encoder.encode(ev.key);
        const kPtr = wasmExports.ease_alloc(bytes.length);
        new Uint8Array(wasmMemory.buffer, kPtr >>> 0, bytes.length).set(bytes);
        dv.setUint32(24, kPtr, true);
        dv.setUint32(28, bytes.length, true);
      } else {
        dv.setUint32(24, 0, true);
        dv.setUint32(28, 0, true);
      }
      return 1;
    },
    poll_keys(outPtr, maxKeys) {
      if (!wasmMemory || !wasmExports || !wasmExports.ease_alloc) return 0;
      const dv = new DataView(wasmMemory.buffer);
      let count = 0;
      for (const k of heldKeys) {
        if (count >= maxKeys) break;
        const bytes = encoder.encode(k);
        const kPtr = wasmExports.ease_alloc(bytes.length);
        new Uint8Array(wasmMemory.buffer, kPtr >>> 0, bytes.length).set(bytes);
        const base = (outPtr >>> 0) + count * 8;
        dv.setUint32(base, kPtr, true);
        dv.setUint32(base + 4, bytes.length, true);
        count++;
      }
      return count;
    },
    random_int(low, high) {
      const lo = Number(low);
      const hi = Number(high);
      return BigInt(Math.floor(Math.random() * (hi - lo + 1)) + lo);
    },
    f64_to_text(val, bufPtr, bufCap) {
      let s;
      if (Number.isNaN(val)) s = "NaN";
      else if (val === Infinity) s = "+Inf";
      else if (val === -Infinity) s = "-Inf";
      else if (val === 0) s = "0";
      else {
        s = val.toString();
        const eIdx = s.indexOf("e");
        if (eIdx !== -1) {
          const neg = s[0] === "-";
          const body = neg ? s.slice(1) : s;
          const [coef, expStr] = body.split("e");
          const exp = parseInt(expStr, 10);
          const parts = coef.split(".");
          const digits = parts[0] + (parts[1] || "");
          const intLen = parts[0].length + exp;
          let fixed;
          if (intLen <= 0) fixed = "0." + "0".repeat(-intLen) + digits;
          else if (intLen >= digits.length) fixed = digits + "0".repeat(intLen - digits.length);
          else fixed = digits.slice(0, intLen) + "." + digits.slice(intLen);
          s = (neg ? "-" : "") + fixed;
        }
      }
      const bytes = encoder.encode(s);
      const n = Math.min(bytes.length, bufCap >>> 0);
      if (wasmMemory && n > 0) {
        new Uint8Array(wasmMemory.buffer, bufPtr >>> 0, n).set(bytes.subarray(0, n));
      }
      return n;
    },
    play_melody(notesListPtr, bpm, wavePtr, waveLen, volume, isForever) {
      try {
        if (!wasmMemory || !notesListPtr) return;
        const dv = new DataView(wasmMemory.buffer);
        const dataPtr = dv.getUint32(notesListPtr >>> 0, true);
        const nLen = dv.getUint32((notesListPtr >>> 0) + 4, true);
        const notes = [];
        for (let i = 0; i < nLen; i++) {
          const elOff = (dataPtr >>> 0) + i * 8;
          const strLen = dv.getUint32(elOff, true);
          const strPtr = dv.getUint32(elOff + 4, true);
          const tok = parseNoteToken(readStr(strPtr, strLen));
          if (tok) notes.push(tok);
        }
        if (notes.length === 0) return;
        const wave = readStr(wavePtr, waveLen) || "triangle";
        const spec = { notes, bpm, wave, volume };
        const actx = ensureAudioCtx();
        if (!actx) return;
        if (isForever) {
          stopBGM();
          activeBGM = spec;
          if (actx.state !== "suspended") {
            startBGMLoop(spec);
          }
          return;
        }
        if (actx.state === "suspended") {
          actx.resume().then(() => scheduleMelody(actx, spec, actx.currentTime + 0.01, false)).catch(() => {});
        } else {
          scheduleMelody(actx, spec, actx.currentTime + 0.01, false);
        }
      } catch (_) {}
    },
    stop_melody() {
      stopBGM();
    },
    ask() { return 0n; },
    load_file() { return 0n; },
    save_file() {},
    sys_args() { return 0; },
    sys_env() { return 0; },
    sys_run() {},
    sys_remove() {},
    sys_stat() {},
    sys_list() { return 0; },
    sys_mkdir() {},
    sys_move() {},
    sys_copy() {},
    sys_append() {},
    sys_cwd() { return 0n; },
    sys_sleep() {},
    sys_exit_code() {},
    sys_exit_msg() {},
    sys_now() { return 0n; },
    sys_clock() { return performance.now(); },
    step_begin() {},
    step_end() {},
    step_fail() {}
  };

  async function boot() {
    let instance;
    if (WebAssembly.instantiateStreaming) {
      try {
        const res = await WebAssembly.instantiateStreaming(fetch("app.wasm"), { env });
        instance = res.instance;
      } catch (_) {
        const buf = await (await fetch("app.wasm")).arrayBuffer();
        instance = (await WebAssembly.instantiate(buf, { env })).instance;
      }
    } else {
      const buf = await (await fetch("app.wasm")).arrayBuffer();
      instance = (await WebAssembly.instantiate(buf, { env })).instance;
    }
    wasmExports = instance.exports;
    wasmMemory = wasmExports.memory;
    const cont = wasmExports.ease_init();
    if (cont && !stopped) {
      const tick = (nowMs) => {
        if (stopped) return;
        const interval = (1000 / (targetFps > 0 ? targetFps : 60)) - 0.5;
        if (lastTickMs !== 0 && (nowMs - lastTickMs) < interval) {
          requestAnimationFrame(tick);
          return;
        }
        lastTickMs = nowMs;
        if (wasmExports.ease_step()) {
          requestAnimationFrame(tick);
        }
      };
      requestAnimationFrame(tick);
    }
  }
  boot().catch((e) => {
    console.error(e);
    if (errEl) errEl.textContent = e.message;
  });
})();
