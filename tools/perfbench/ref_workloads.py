import json
import sys
import time


def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


def run_fib35(_wad_path):
    return str(fib(35))


def run_grid_simd_project(_wad_path):
    size = 200 * 200
    g = [1] * size
    other = [2] * size
    for _ in range(100):
        tmp = [g[i] * 2 + other[i] for i in range(size)]
        g = [(x % 97) + 1 for x in tmp]
    return str(sum(g))


def run_grid_point_updates(_wad_path):
    g = [0] * (100 * 100)
    for i in range(2000):
        x = (i * 37) % 100
        y = (i * 73) % 100
        val = ((i * 17) % 997) + 1
        nxt = g.copy()
        nxt[y * 100 + x] = val
        g = nxt
    return str(sum(g))


def run_map_lookups(_wad_path):
    m = {}
    for i in range(1, 5001):
        m[f"k_{i}"] = (i * 31) % 1000
    acc = 0
    for j in range(1, 20001):
        idx = ((j * 97) % 6500) + 1
        acc += m.get(f"k_{idx}", 0)
    return str(acc)


def u32le(buf, off):
    return buf[off] + buf[off + 1] * 256 + buf[off + 2] * 65536 + buf[off + 3] * 16777216


def run_binary_load_4mb(wad_path):
    with open(wad_path, "rb") as f:
        buf = f.read()
    magic_sum = buf[0] + buf[1] + buf[2] + buf[3]
    num_lumps = u32le(buf, 4)
    dir_offset = u32le(buf, 8)
    acc = magic_sum + num_lumps + dir_offset
    for i in range(num_lumps):
        base = dir_offset + i * 16
        filepos = u32le(buf, base)
        lsize = u32le(buf, base + 4)
        name0 = buf[base + 8]
        acc += filepos + lsize + name0
    return str(acc)


RUNNERS = {
    "fib35": run_fib35,
    "grid_simd_project": run_grid_simd_project,
    "grid_point_updates": run_grid_point_updates,
    "map_lookups": run_map_lookups,
    "binary_load_4mb": run_binary_load_4mb,
}


def peak_rss_mb():
    try:
        import resource

        r = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
        if sys.platform == "darwin":
            return r / (1024 * 1024)
        return r / 1024
    except Exception:
        return 0.0


def main():
    workload = sys.argv[1]
    wad_path = sys.argv[2] if len(sys.argv) > 2 else ""
    warmup_runs = int(sys.argv[3]) if len(sys.argv) > 3 else 1
    timed_runs = int(sys.argv[4]) if len(sys.argv) > 4 else 5

    fn = RUNNERS[workload]
    output = ""
    for _ in range(warmup_runs):
        output = fn(wad_path)

    samples_ms = []
    for _ in range(timed_runs):
        t0 = time.perf_counter()
        output = fn(wad_path)
        samples_ms.append((time.perf_counter() - t0) * 1000.0)

    print(
        json.dumps(
            {
                "compileMs": 0.0,
                "execSamplesMs": samples_ms,
                "totalSamplesMs": samples_ms,
                "output": output,
                "peakRssMB": peak_rss_mb(),
            }
        ),
        end="",
    )


if __name__ == "__main__":
    main()
