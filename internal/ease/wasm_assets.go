package ease

const wasmIndexHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Ease App</title>
  <style>
    body { margin: 0; background: #0f172a; color: #e2e8f0; font-family: system-ui, sans-serif; display: flex; flex-direction: column; align-items: center; padding: 16px; }
    #ease-stage { position: relative; display: inline-block; max-width: 100%; border: 1px solid #334155; border-radius: 6px; overflow: hidden; background: #000; }
    #ease-gl-canvas { position: absolute; inset: 0; width: 100%; height: 100%; display: block; pointer-events: none; }
    #ease-canvas { position: relative; display: block; max-width: 100%; background: transparent; }
    #ease-debug-panel { display: none; width: 100%; max-width: 820px; margin-top: 12px; background: #1e293b; border: 1px solid #334155; border-radius: 6px; padding: 10px; font-family: monospace; font-size: 12px; white-space: pre-wrap; }
    #ease-error { color: #f87171; margin-top: 8px; font-family: monospace; white-space: pre-wrap; }
  </style>
</head>
<body>
  <div id="ease-stage">
    <canvas id="ease-gl-canvas" width="800" height="600"></canvas>
    <canvas id="ease-canvas" width="800" height="600"></canvas>
  </div>
  <div id="ease-error"></div>
  <div id="ease-debug-panel">
    <strong>Ease Debug (?debug=1)</strong>
    <pre id="ease-frame-state">{}</pre>
    <pre id="ease-console"></pre>
  </div>
  <script src="ease_host.js"></script>
</body>
</html>
`

const wasmHostJS = `(function () {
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
  let warnedNoWebGLRaster = false;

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

  // Reusable WebGL2 raster resources
  let rasterProg = null;
  let rasterVAO = null;
  let rasterVBO = null;
  let rasterVertData = new Float32Array(0);
  let rasterUniforms = null;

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

  function worldToCameraVec(dx, dy, dz, cy, sy, cp, sp, cr, sr) {
    const x1 = dx * cy - dz * sy;
    const z1 = dx * sy + dz * cy;
    const y2 = dy * cp - z1 * sp;
    const z2 = dy * sp + z1 * cp;
    const x3 = x1 * cr - y2 * sr;
    const y3 = x1 * sr + y2 * cr;
    return [x3, y3, z2];
  }

  function decodeRasterMesh(dv, readStrFn) {
    const camX = dv.getFloat32(0, true);
    const camY = dv.getFloat32(4, true);
    const camZ = dv.getFloat32(8, true);
    const yaw = dv.getFloat32(12, true);
    const pitch = dv.getFloat32(16, true);
    const roll = dv.getFloat32(20, true);
    const fov = dv.getFloat32(24, true);
    const triCount = dv.getUint32(28, true);
    const lightCount = dv.getUint32(32, true);

    let off = 36;
    const triangles = new Array(triCount);
    for (let i = 0; i < triCount; i++) {
      const ax = dv.getFloat32(off, true), ay = dv.getFloat32(off + 4, true), az = dv.getFloat32(off + 8, true);
      const bx = dv.getFloat32(off + 12, true), by = dv.getFloat32(off + 16, true), bz = dv.getFloat32(off + 20, true);
      const cx = dv.getFloat32(off + 24, true), cy = dv.getFloat32(off + 28, true), cz = dv.getFloat32(off + 32, true);
      const cp = dv.getUint32(off + 36, true);
      const cl = dv.getUint32(off + 40, true);
      off += 44;
      triangles[i] = { a: [ax, ay, az], b: [bx, by, bz], c: [cx, cy, cz], color: readStrFn(cp, cl) };
    }
    const lights = new Array(lightCount);
    for (let i = 0; i < lightCount; i++) {
      const lx = dv.getFloat32(off, true), ly = dv.getFloat32(off + 4, true), lz = dv.getFloat32(off + 8, true);
      const intensity = dv.getFloat32(off + 12, true);
      const cp = dv.getUint32(off + 16, true);
      const cl = dv.getUint32(off + 20, true);
      off += 24;
      lights[i] = { pos: [lx, ly, lz], intensity, color: readStrFn(cp, cl) };
    }
    return { cam: { x: camX, y: camY, z: camZ, yaw, pitch, roll, fov }, triangles, lights };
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

  function ensureRasterPipeline() {
    if (rasterProg) return true;
    const vs = "#version 300 es\n" +
      "layout(location=0) in vec3 aPos;\n" +
      "layout(location=1) in vec3 aCol;\n" +
      "uniform vec3 uCamPos;\n" +
      "uniform vec2 uYaw;\n" +
      "uniform vec2 uPitch;\n" +
      "uniform vec2 uRoll;\n" +
      "uniform vec2 uScale;\n" +
      "uniform float uNear;\n" +
      "uniform float uFar;\n" +
      "out vec3 vColor;\n" +
      "out float vCamZ;\n" +
      "void main() {\n" +
      "  vec3 d = aPos - uCamPos;\n" +
      "  float x1 = d.x * uYaw.x - d.z * uYaw.y;\n" +
      "  float z1 = d.x * uYaw.y + d.z * uYaw.x;\n" +
      "  float y2 = d.y * uPitch.x - z1 * uPitch.y;\n" +
      "  float z2 = d.y * uPitch.y + z1 * uPitch.x;\n" +
      "  float x3 = x1 * uRoll.x - y2 * uRoll.y;\n" +
      "  float y3 = x1 * uRoll.y + y2 * uRoll.x;\n" +
      "  float cz = z2;\n" +
      "  float clipX = x3 * uScale.x;\n" +
      "  float clipY = y3 * uScale.y;\n" +
      "  float A = (uFar + uNear) / (uFar - uNear);\n" +
      "  float B = (-2.0 * uFar * uNear) / (uFar - uNear);\n" +
      "  gl_Position = vec4(clipX, clipY, A * cz + B, cz);\n" +
      "  vColor = aCol;\n" +
      "  vCamZ = cz;\n" +
      "}\n";
    const fs = "#version 300 es\n" +
      "precision mediump float;\n" +
      "in vec3 vColor;\n" +
      "in float vCamZ;\n" +
      "out vec4 outColor;\n" +
      "void main() {\n" +
      "  float fog = exp(-max(vCamZ, 0.0) * 0.055);\n" +
      "  vec3 fogCol = vec3(0.04, 0.055, 0.095);\n" +
      "  vec3 c = min(vec3(1.0), fogCol * (1.0 - fog) + vColor * fog);\n" +
      "  outColor = vec4(c, 1.0);\n" +
      "}\n";
    rasterProg = linkProgram(vs, fs);
    if (!rasterProg) return false;
    rasterVAO = gl.createVertexArray();
    rasterVBO = gl.createBuffer();
    gl.bindVertexArray(rasterVAO);
    gl.bindBuffer(gl.ARRAY_BUFFER, rasterVBO);
    gl.enableVertexAttribArray(0);
    gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 24, 0);
    gl.enableVertexAttribArray(1);
    gl.vertexAttribPointer(1, 3, gl.FLOAT, false, 24, 12);
    gl.bindVertexArray(null);
    rasterUniforms = {
      camPos: gl.getUniformLocation(rasterProg, "uCamPos"),
      yaw: gl.getUniformLocation(rasterProg, "uYaw"),
      pitch: gl.getUniformLocation(rasterProg, "uPitch"),
      roll: gl.getUniformLocation(rasterProg, "uRoll"),
      scale: gl.getUniformLocation(rasterProg, "uScale"),
      near: gl.getUniformLocation(rasterProg, "uNear"),
      far: gl.getUniformLocation(rasterProg, "uFar")
    };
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
      const text = readStr(tp, tl);
      const col = resolveColor(readStr(cp, cl));
      ctx.fillStyle = col;
      ctx.font = size + "px monospace";
      ctx.textBaseline = "top";
      ctx.fillText(text, x, y);
      if (dbgShapes) dbgShapes.push({ type: "label", x, y, size, content: text, color: col });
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
    present_scene(ptr, len) {
      if (!wasmMemory || !ctx) return;
      const dv = new DataView(wasmMemory.buffer, ptr >>> 0, len >>> 0);
      let off = 0;
      const bgPtr = dv.getUint32(off, true); off += 4;
      const bgLen = dv.getUint32(off, true); off += 4;
      const count = dv.getUint32(off, true); off += 4;
      const bgStr = readStr(bgPtr, bgLen);
      const bg = resolveColor(bgStr);
      if (gl) {
        const [r, g, b] = resolveColorRGB(bgStr);
        gl.clearColor(r, g, b, 1.0);
        gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
        ctx.clearRect(0, 0, canvas.width, canvas.height);
      } else {
        ctx.fillStyle = bg;
        ctx.fillRect(0, 0, canvas.width, canvas.height);
      }

      const dbgShapes = debugMode ? [] : null;
      for (let i = 0; i < count; i++) {
        off = renderShapeOp(dv, off, dbgShapes);
      }
      frameCount++;
      if (debugMode && frameStateEl) {
        frameStateEl.textContent = JSON.stringify({ frame: frameCount, background: bg, shapes: dbgShapes, queuedEvents: eventQueue.length }, null, 2);
      }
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
    raster_mesh(bufPtr, bufLen) {
      if (!wasmMemory || bufLen < 36) return;
      if (!gl || !ensureRasterPipeline()) {
        if (!warnedNoWebGLRaster) {
          warnedNoWebGLRaster = true;
          console.warn("screen:raster requires WebGL2; skipping 3D render on Canvas 2D fallback.");
        }
        return;
      }
      const dv = new DataView(wasmMemory.buffer, bufPtr >>> 0, bufLen >>> 0);
      const scene = decodeRasterMesh(dv, readStr);
      const triCount = scene.triangles.length;
      if (triCount === 0) return;

      const maxLights = Math.min(scene.lights.length, 16);
      const lightRGB = new Array(maxLights);
      for (let i = 0; i < maxLights; i++) {
        lightRGB[i] = resolveColorRGB(scene.lights[i].color);
      }

      const floatsNeeded = triCount * 18;
      if (rasterVertData.length < floatsNeeded) {
        rasterVertData = new Float32Array(floatsNeeded);
      }
      let f = 0;
      for (let i = 0; i < triCount; i++) {
        const tri = scene.triangles[i];
        const a = tri.a, b = tri.b, c = tri.c;
        const [baseR, baseG, baseB] = resolveColorRGB(tri.color);

        const abx = b[0] - a[0], aby = b[1] - a[1], abz = b[2] - a[2];
        const acx = c[0] - a[0], acy = c[1] - a[1], acz = c[2] - a[2];
        let nx = aby * acz - abz * acy;
        let ny = abz * acx - abx * acz;
        let nz = abx * acy - aby * acx;
        const nLen = Math.hypot(nx, ny, nz);
        if (nLen < 1e-9) { nx = 0; ny = 1; nz = 0; }
        else { nx /= nLen; ny /= nLen; nz /= nLen; }

        const cx = (a[0] + b[0] + c[0]) / 3;
        const cy = (a[1] + b[1] + c[1]) / 3;
        const cz = (a[2] + b[2] + c[2]) / 3;
        const ndotl = Math.abs(nx * SUN_X + ny * SUN_Y + nz * SUN_Z);
        let litR = 0.22 + 0.55 * ndotl;
        let litG = 0.24 + 0.55 * ndotl;
        let litB = 0.30 + 0.55 * ndotl;

        for (let li = 0; li < maxLights; li++) {
          const l = scene.lights[li];
          const dx = l.pos[0] - cx, dy = l.pos[1] - cy, dz = l.pos[2] - cz;
          const d2 = dx * dx + dy * dy + dz * dz;
          if (d2 < 250.0) {
            const d = Math.sqrt(d2);
            let att = l.intensity / (1.0 + d2 * 0.18);
            if (d > 1e-5) {
              att *= (0.35 + 0.65 * Math.abs((nx * dx + ny * dy + nz * dz) / d));
            }
            const lr = lightRGB[li];
            litR += lr[0] * att;
            litG += lr[1] * att;
            litB += lr[2] * att;
          }
        }
        const cr = baseR * litR, cg = baseG * litG, cb = baseB * litB;
        rasterVertData[f++] = a[0]; rasterVertData[f++] = a[1]; rasterVertData[f++] = a[2];
        rasterVertData[f++] = cr;   rasterVertData[f++] = cg;   rasterVertData[f++] = cb;
        rasterVertData[f++] = b[0]; rasterVertData[f++] = b[1]; rasterVertData[f++] = b[2];
        rasterVertData[f++] = cr;   rasterVertData[f++] = cg;   rasterVertData[f++] = cb;
        rasterVertData[f++] = c[0]; rasterVertData[f++] = c[1]; rasterVertData[f++] = c[2];
        rasterVertData[f++] = cr;   rasterVertData[f++] = cg;   rasterVertData[f++] = cb;
      }

      const cam = scene.cam;
      const fovDeg = (cam.fov > 1 && cam.fov < 179) ? cam.fov : 70;
      const fbW = glCanvas.width || 1;
      const fbH = glCanvas.height || 1;
      const tanHalf = Math.tan((fovDeg * Math.PI / 180) * 0.5);
      const scaleY = 1.0 / tanHalf;
      const scaleX = scaleY * (fbH / fbW);

      gl.viewport(0, 0, fbW, fbH);
      gl.enable(gl.DEPTH_TEST);
      gl.depthFunc(gl.LESS);
      gl.disable(gl.CULL_FACE);
      gl.useProgram(rasterProg);
      gl.uniform3f(rasterUniforms.camPos, cam.x, cam.y, cam.z);
      gl.uniform2f(rasterUniforms.yaw, Math.cos(cam.yaw), Math.sin(cam.yaw));
      gl.uniform2f(rasterUniforms.pitch, Math.cos(cam.pitch), Math.sin(cam.pitch));
      gl.uniform2f(rasterUniforms.roll, Math.cos(cam.roll), Math.sin(cam.roll));
      gl.uniform2f(rasterUniforms.scale, scaleX, scaleY);
      gl.uniform1f(rasterUniforms.near, 0.15);
      gl.uniform1f(rasterUniforms.far, 1000.0);

      gl.bindVertexArray(rasterVAO);
      gl.bindBuffer(gl.ARRAY_BUFFER, rasterVBO);
      gl.bufferData(gl.ARRAY_BUFFER, rasterVertData.subarray(0, f), gl.STREAM_DRAW);
      gl.drawArrays(gl.TRIANGLES, 0, triCount * 3);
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
    sys_clock() { return 0; },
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
`
