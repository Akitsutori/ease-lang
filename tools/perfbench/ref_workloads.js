"use strict";

const fs = require("fs");
const { performance } = require("perf_hooks");

const workload = process.argv[2];
const wadPath = process.argv[3] || "";
const warmupRuns = parseInt(process.argv[4] || "1", 10);
const timedRuns = parseInt(process.argv[5] || "5", 10);

function fib(n) {
  if (n < 2) return n;
  return fib(n - 1) + fib(n - 2);
}

function runFib35() {
  return String(fib(35));
}

function runGridSIMDProject() {
  const size = 200 * 200;
  let g = new Float64Array(size);
  g.fill(1);
  const other = new Float64Array(size);
  other.fill(2);
  let tmp = new Float64Array(size);
  let nxt = new Float64Array(size);
  for (let iter = 0; iter < 100; iter++) {
    for (let i = 0; i < size; i++) {
      tmp[i] = g[i] * 2 + other[i];
    }
    for (let i = 0; i < size; i++) {
      nxt[i] = (tmp[i] % 97) + 1;
    }
    const swap = g;
    g = nxt;
    nxt = swap;
  }
  let sum = 0;
  for (let i = 0; i < size; i++) sum += g[i];
  return String(sum);
}

function runGridPointUpdates() {
  let g = new Float64Array(100 * 100);
  for (let i = 0; i < 2000; i++) {
    const x = ((i * 37) % 100);
    const y = ((i * 73) % 100);
    const val = ((i * 17) % 997) + 1;
    const nxt = new Float64Array(g);
    nxt[y * 100 + x] = val;
    g = nxt;
  }
  let sum = 0;
  for (let i = 0; i < g.length; i++) sum += g[i];
  return String(sum);
}

function runMapLookups() {
  const m = new Map();
  for (let i = 1; i <= 5000; i++) {
    m.set("k_" + i, (i * 31) % 1000);
  }
  let acc = 0;
  for (let j = 1; j <= 20000; j++) {
    const idx = ((j * 97) % 6500) + 1;
    const v = m.get("k_" + idx);
    acc += v !== undefined ? v : 0;
  }
  return String(acc);
}

function u32le(buf, off) {
  return (
    buf[off] +
    buf[off + 1] * 256 +
    buf[off + 2] * 65536 +
    buf[off + 3] * 16777216
  );
}

function runBinaryLoad4MB() {
  const buf = fs.readFileSync(wadPath);
  const magicSum = buf[0] + buf[1] + buf[2] + buf[3];
  const numLumps = u32le(buf, 4);
  const dirOffset = u32le(buf, 8);
  let acc = magicSum + numLumps + dirOffset;
  for (let i = 0; i < numLumps; i++) {
    const base = dirOffset + i * 16;
    const filepos = u32le(buf, base);
    const lsize = u32le(buf, base + 4);
    const name0 = buf[base + 8];
    acc += filepos + lsize + name0;
  }
  return String(acc);
}

const runners = {
  fib35: runFib35,
  grid_simd_project: runGridSIMDProject,
  grid_point_updates: runGridPointUpdates,
  map_lookups: runMapLookups,
  binary_load_4mb: runBinaryLoad4MB,
};

const fn = runners[workload];
if (!fn) {
  process.stderr.write("unknown workload: " + workload + "\n");
  process.exit(1);
}

let output = "";
for (let i = 0; i < warmupRuns; i++) {
  output = fn();
}

const samplesMs = [];
for (let i = 0; i < timedRuns; i++) {
  const t0 = performance.now();
  output = fn();
  samplesMs.push(performance.now() - t0);
}

const rssMB = process.memoryUsage.rss() / (1024 * 1024);
process.stdout.write(JSON.stringify({
  compileMs: 0,
  execSamplesMs: samplesMs,
  totalSamplesMs: samplesMs,
  output,
  peakRssMB: rssMB,
}));
