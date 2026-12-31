"use strict";

const fs = require("fs");
const { performance } = require("perf_hooks");

const wasmPath = process.argv[2];
const warmupRuns = parseInt(process.argv[3] || "1", 10);
const timedRuns = parseInt(process.argv[4] || "5", 10);

const dec = new TextDecoder("utf-8");
const enc = new TextEncoder();

function formatF64(val) {
  if (Number.isNaN(val)) return "NaN";
  if (val === Infinity) return "+Inf";
  if (val === -Infinity) return "-Inf";
  if (val === 0) return "0";
  let s = val.toString();
  const eIdx = s.indexOf("e");
  if (eIdx !== -1) {
    const neg = s[0] === "-";
    const body = neg ? s.slice(1) : s;
    const [coef, expStr] = body.split("e");
    const exp = parseInt(expStr, 10);
    const parts = coef.split(".");
    const digits = parts[0] + (parts[1] || "");
    const intLen = parts[0].length + exp;
    if (intLen <= 0) s = "0." + "0".repeat(-intLen) + digits;
    else if (intLen >= digits.length) s = digits + "0".repeat(intLen - digits.length);
    else s = digits.slice(0, intLen) + "." + digits.slice(intLen);
    if (neg) s = "-" + s;
  }
  return s;
}

function makeEnv(state) {
  function readStr(ptr, len) {
    if (!ptr || len <= 0) return "";
    return dec.decode(new Uint8Array(state.memory.buffer, ptr >>> 0, len >>> 0));
  }

  function allocBytes(buf) {
    if (buf.length === 0) return [0, 0];
    const ptr = state.exports.ease_alloc(buf.length) >>> 0;
    new Uint8Array(state.memory.buffer, ptr, buf.length).set(buf);
    return [ptr, buf.length];
  }

  function allocPackedText(str) {
    const buf = enc.encode(str);
    const [ptr, len] = allocBytes(buf);
    return (BigInt(ptr) << 32n) | BigInt(len);
  }

  function buildListFromBytes(raw) {
    const capN = Math.max(raw.length, 4);
    const hdr = state.exports.ease_list_new(capN) >>> 0;
    const dv = new DataView(state.memory.buffer);
    const dataPtr = dv.getUint32(hdr, true) >>> 0;
    const f64View = new Float64Array(state.memory.buffer, dataPtr, raw.length);
    for (let i = 0; i < raw.length; i++) {
      f64View[i] = raw[i];
    }
    dv.setUint32(hdr + 4, raw.length, true);
    // Maintain 6B COW invariant: usedLen at dataPtr - 8.
    dv.setUint32(dataPtr - 8, raw.length, true);
    return hdr;
  }

  function writeLoadErr(outStatusPtr, status, msg) {
    const dv = new DataView(state.memory.buffer);
    dv.setUint32(outStatusPtr >>> 0, status, true);
    dv.setBigUint64((outStatusPtr >>> 0) + 8, allocPackedText(msg), true);
    return 0n;
  }

  return {
    env: {
      log(ptr, len) {
        state.prints.push(readStr(ptr, len));
      },
      panic(ptr, len) {
        throw new Error("WASM panic: " + readStr(ptr, len));
      },
      open_screen() {},
      clear_screen() {},
      draw_shape() {},
      blit_grid() {},
      upload_texture() { return 1; },
      upload_rgba() { return 1; },
      upload_image_bytes() { return 1; },
      render_world() {},
      export_glb() { return 0; },
      export_png() { return 0; },
      poll_event() { return 0; },
      poll_keys() { return 0; },
      random_int(min, max) {
        const lo = Number(min), hi = Number(max);
        const val = Math.floor((lo + hi) / 2);
        return typeof min === "bigint" ? BigInt(val) : val;
      },
      play_melody() {},
      stop_melody() {},
      f64_to_text(val, bufPtr, bufCap) {
        const bytes = enc.encode(formatF64(val));
        const n = Math.min(bytes.length, bufCap >>> 0);
        if (state.memory && n > 0) {
          new Uint8Array(state.memory.buffer, bufPtr >>> 0, n).set(bytes.subarray(0, n));
        }
        return n;
      },
      ask() { return 0n; },
      load_file(pathPtr, pathLen, mode, outStatusPtr) {
        const filePath = readStr(pathPtr, pathLen);
        try {
          const raw = fs.readFileSync(filePath);
          const dv = new DataView(state.memory.buffer);
          if (mode === 1) {
            const listPtr = buildListFromBytes(raw);
            // Refresh dv in case memory grew during ease_list_new.
            new DataView(state.memory.buffer).setUint32(outStatusPtr >>> 0, 0, true);
            return BigInt(listPtr);
          }
          const text = dec.decode(raw).replace(/^\uFEFF/, "");
          const packed = allocPackedText(text);
          new DataView(state.memory.buffer).setUint32(outStatusPtr >>> 0, 0, true);
          return packed;
        } catch (err) {
          return writeLoadErr(outStatusPtr, 1, String(err));
        }
      },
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
      sys_exit_code(code) {
        throw new Error("sys_exit_code: " + code);
      },
      sys_exit_msg(ptr, len) {
        throw new Error("sys_exit_msg: " + readStr(ptr, len));
      },
      sys_now() { return allocPackedText(new Date().toISOString()); },
      sys_clock() { return performance.now(); },
      step_begin() {},
      step_end() {},
      step_fail() {},
    },
  };
}

(async () => {
  const wasmBytes = fs.readFileSync(wasmPath);

  const compileT0 = performance.now();
  const wasmMod = await WebAssembly.compile(wasmBytes);
  const compileMs = performance.now() - compileT0;

  async function runOnce() {
    const state = { memory: null, exports: null, prints: [] };
    const instT0 = performance.now();
    const instance = await WebAssembly.instantiate(wasmMod, makeEnv(state));
    const instMs = performance.now() - instT0;
    state.exports = instance.exports;
    state.memory = instance.exports.memory;

    const execT0 = performance.now();
    const initRet = instance.exports.ease_init ? instance.exports.ease_init() : 0;
    if (initRet !== 0 && instance.exports.ease_step) {
      let steps = 0;
      while (steps < 1000000) {
        if (instance.exports.ease_step() === 0) break;
        steps++;
      }
    }
    const execMs = performance.now() - execT0;
    return {
      instMs,
      execMs,
      output: state.prints.join("\n").trim(),
    };
  }

  let firstInstMs = 0;
  let output = "";
  for (let i = 0; i < warmupRuns; i++) {
    const r = await runOnce();
    if (i === 0) firstInstMs = r.instMs;
    output = r.output;
  }

  const execSamplesMs = [];
  const totalSamplesMs = [];
  for (let i = 0; i < timedRuns; i++) {
    const r = await runOnce();
    execSamplesMs.push(r.execMs);
    totalSamplesMs.push(r.instMs + r.execMs);
    output = r.output;
  }

  const rssMB = process.memoryUsage.rss() / (1024 * 1024);
  process.stdout.write(JSON.stringify({
    compileMs: compileMs + firstInstMs,
    execSamplesMs,
    totalSamplesMs,
    output,
    peakRssMB: rssMB,
  }));
})().catch((err) => {
  process.stderr.write(String(err && err.stack ? err.stack : err) + "\n");
  process.exit(1);
});
