#!/usr/bin/env python3
"""Measure tokens/s and TTFT from Janus or llama-server streaming API.

Matches scripts/speed_test.ps1: each streamed content delta = 1 token;
tok/s = (tokens - 1) / (wall_time - time_to_first_token) after the first chunk.
"""
import json
import sys
import time
import urllib.request


def _base_url(host: str) -> str:
    base = host.rstrip("/")
    if "://" not in base:
        base = f"http://{base}"
    if not base.endswith("/v1"):
        base = base.rstrip("/") + "/v1"
    return base


def measure_once(
    host: str,
    prompt: str,
    max_tokens: int = 128,
    wall_limit: float | None = None,
) -> tuple[float | None, float, int, str]:
    url = f"{_base_url(host)}/chat/completions"
    body = json.dumps(
        {
            "model": "local",
            "temperature": 0,
            "max_tokens": max_tokens,
            "stream": True,
            "messages": [{"role": "user", "content": prompt}],
        }
    ).encode()
    req = urllib.request.Request(
        url, data=body, headers={"Content-Type": "application/json"}, method="POST"
    )
    t0 = time.perf_counter()
    first: float | None = None
    tokens = 0
    content: list[str] = []
    resp = urllib.request.urlopen(req, timeout=120)
    while True:
        if wall_limit is not None and time.perf_counter() - t0 >= wall_limit:
            break
        line = resp.readline()
        if not line:
            break
        line = line.decode("utf-8", errors="replace").strip()
        if not line.startswith("data:"):
            continue
        payload = line[5:].strip()
        if payload == "[DONE]":
            break
        chunk = json.loads(payload)
        piece = chunk.get("choices", [{}])[0].get("delta", {}).get("content") or ""
        if not piece:
            continue
        if first is None:
            first = time.perf_counter() - t0
        tokens += 1
        content.append(piece)
    total = time.perf_counter() - t0
    if tokens <= 1 or first is None:
        return first, 0.0, tokens, "".join(content).strip()
    gen = tokens - 1
    dur = total - first
    if dur <= 0:
        dur = 0.001
    tps = gen / dur
    return first, tps, tokens, "".join(content).strip()


def speed_test_median(host: str, prompt: str | None = None, runs: int = 3) -> float:
    prompt = prompt or "Write a 300-word story about a lighthouse."
    rates: list[float] = []
    for _ in range(runs):
        _, tps, _, _ = measure_once(host, prompt, max_tokens=128)
        rates.append(tps)
    rates.sort()
    return rates[len(rates) // 2]


if __name__ == "__main__":
    host = sys.argv[1]
    mode = sys.argv[2]
    prompt = (
        sys.argv[3]
        if len(sys.argv) > 3
        else "Write a 300-word story about a lighthouse."
    )
    if mode == "ttft":
        ttft, _, _, ans = measure_once(host, prompt, max_tokens=256)
        print(f"{ttft:.3f}" if ttft is not None else "0.000")
        print(ans[:80])
    elif mode == "speed_test":
        med = speed_test_median(host, prompt if len(sys.argv) > 3 else None)
        print(f"median_tps={med:.2f}")
    else:
        limit = float(mode)
        ttft, tps, ntok, ans = measure_once(
            host, prompt, max_tokens=256, wall_limit=limit
        )
        ttft_s = ttft if ttft is not None else 0.0
        print(f"ttft={ttft_s:.3f} tps={tps:.2f} tokens={ntok}")
        print(ans[:120])
