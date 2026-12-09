#!/usr/bin/env python3
"""Ablation probe: do goals / intentions / reflection change the chat reply?

Replays real chat turns recorded in public.diagnostic_model_runs against the
chat model twice (or more): once with the prompt as recorded, once with the
"目标与打算" items and/or "正在形成的自我认识" removed. Same model, same
sampling, several repeats each, so the variant effect can be compared with
plain sampling noise.

No dependencies beyond the Python standard library. Nothing is written to the
database; the script only reads an exported JSONL file.

Offline (no database, no Core): scripts/probes/inner_life_scenarios.jsonl holds
10 synthetic turns for one invented character (goal / self / neutral kinds),
rendered with the project's real chat prompt renderers. Use it directly:

  python3 scripts/probes/inner_life_ablation.py scripts/probes/inner_life_scenarios.jsonl \
      --model <MeroMero model id> --samples 10 --repeats 3 --variants full,no_goals,no_self,bare

Real turns instead — Step 1, export recent chat turns (where the database is reachable):

  psql "$DATABASE_URL" -At -f scripts/probes/inner_life_ablation_export.sql > runs.jsonl

Step 2 — run the probe on the Mac (MeroMero on its OpenAI-compatible server):

  python3 scripts/probes/inner_life_ablation.py runs.jsonl \
      --base-url http://127.0.0.1:11234/v1 --samples 12 --repeats 3

  Options worth knowing:
    --variants full,bare            (default) all / none of the sections
    --variants full,no_goals,no_self,bare   isolate goals vs. reflection
    --model <id>                    override the model id stored with the run
    --api-key <key>                 or env OPENAI_API_KEY
    --out <dir>                     report directory (default ./ablation-<time>)

Output: <out>/report.md (side-by-side replies, removed text, numbers) and
<out>/raw.jsonl (every request variant and raw response).

How to read the numbers:
  within  = similarity between repeats of the same variant (sampling noise)
  across  = similarity between full and the ablated variant
  gap     = within - across. Near 0 means removing the section changes the
            reply no more than re-rolling does, i.e. the section has no effect.
  echo    = share of replies that reuse a 3-character phrase from the removed
            text. The ablated variant cannot see that text, so its echo is the
            coincidence baseline; full echo far above it means the reply
            actually draws on goals / reflection.
"""

from __future__ import annotations

import argparse
import itertools
import json
import os
import random
import re
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path

GOAL_HEADINGS = {"目标", "目标设置", "打算"}
SELF_HEADINGS = {"正在形成的自我认识"}

VARIANTS = {
    "full": set(),
    "no_goals": GOAL_HEADINGS,
    "no_self": SELF_HEADINGS,
    "bare": GOAL_HEADINGS | SELF_HEADINGS,
}

HEADING_RE = re.compile(r"^(#{1,6})\s+(.*?)\s*$")

REPLY_TOOL = {
    "type": "function",
    "function": {
        "name": "conversation_reply",
        "description": (
            "Send your private message to the other person. A photo, a change of clothes "
            "or setting off now is marked with an action tag in the last part "
            "([拍照: …] / [换装: …] / [出发: …] / [买下: …]). parts is the message in "
            "order: speech, action and thought; decision only needs a short response_intent."
        ),
        "parameters": {
            "type": "object",
            "properties": {
                "parts": {
                    "type": "array",
                    "minItems": 1,
                    "description": (
                        "Your reply in the order it happens. speech: words you actually send; "
                        "one item per chat bubble. action: your visible action or expression, "
                        "without parentheses. thought: your inner voice, which the other person "
                        "does not hear. Use at least one speech or action item."
                    ),
                    "items": {
                        "type": "object",
                        "properties": {
                            "type": {"type": "string", "enum": ["speech", "action", "thought"]},
                            "text": {"type": "string"},
                        },
                        "required": ["type", "text"],
                    },
                },
                "decision": {
                    "type": "object",
                    "properties": {"response_intent": {"type": "string"}},
                    "required": ["response_intent"],
                },
            },
            "required": ["parts", "decision"],
        },
    },
}


# ---------------------------------------------------------------- prompt edits

def content_text(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(p.get("text", "") for p in content if isinstance(p, dict))
    return ""


def strip_sections(text: str, headings: set[str]) -> tuple[str, list[str]]:
    """Remove markdown sections whose heading text is in `headings`.

    A removed section runs until the next heading of the same or higher level.
    Top-level headings left with no body are dropped too. Returns the new text
    and the removed blocks (for the report and the echo metric).
    """
    if not headings:
        return text, []
    lines = text.split("\n")
    out: list[str] = []
    removed: list[str] = []
    skip_level = 0
    current: list[str] = []
    for line in lines:
        m = HEADING_RE.match(line)
        if skip_level:
            if m and len(m.group(1)) <= skip_level:
                removed.append("\n".join(current).strip())
                current, skip_level = [], 0
            else:
                current.append(line)
                continue
        if m and m.group(2) in headings:
            skip_level = len(m.group(1))
            current = [line]
            continue
        out.append(line)
    if skip_level:
        removed.append("\n".join(current).strip())

    # drop headings that now have nothing under them before the next same/higher heading
    cleaned: list[str] = []
    for i, line in enumerate(out):
        m = HEADING_RE.match(line)
        if m:
            level = len(m.group(1))
            body = False
            for nxt in out[i + 1:]:
                n = HEADING_RE.match(nxt)
                if n and len(n.group(1)) <= level:
                    break
                if nxt.strip():
                    body = True
                    break
            if not body:
                continue
        cleaned.append(line)
    return "\n".join(cleaned), [r for r in removed if r]


def build_variant(messages: list[dict], headings: set[str]) -> tuple[list[dict], list[str]]:
    result, removed = [], []
    for msg in messages:
        msg = dict(msg)
        if isinstance(msg.get("content"), (str, list)) and headings:
            new_text, gone = strip_sections(content_text(msg["content"]), headings)
            if gone:
                msg["content"] = new_text
                removed.extend(gone)
        result.append(msg)
    return result, removed


def sections_present(messages: list[dict]) -> dict[str, int]:
    """Characters under each heading of interest (0 when absent)."""
    sizes = {}
    for name in sorted(GOAL_HEADINGS | SELF_HEADINGS):
        total = 0
        for msg in messages:
            _, gone = strip_sections(content_text(msg.get("content")), {name})
            total += sum(len(g) for g in gone)
        sizes[name] = total
    return sizes


def clean_history(messages: list[dict]) -> tuple[list[dict], int]:
    """Keep system/user/assistant text only; tool traffic is not replayable here."""
    kept, dropped = [], 0
    for msg in messages:
        role = msg.get("role")
        if role not in ("system", "user", "assistant"):
            dropped += 1
            continue
        text = content_text(msg.get("content"))
        if role == "assistant" and not text.strip():
            dropped += 1
            continue
        kept.append({"role": role, "content": text})
    return kept, dropped


# ---------------------------------------------------------------- loading

def load_runs(path: Path) -> list[dict]:
    runs = []
    for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        line = line.strip()
        if not line:
            continue
        try:
            row = json.loads(line)
        except json.JSONDecodeError as exc:
            print(f"skip line {n}: {exc}", file=sys.stderr)
            continue
        prompt = row.get("prompt")
        if isinstance(prompt, dict):
            prompt = prompt.get("messages")
        if not isinstance(prompt, list) or not prompt:
            continue
        if prompt[-1].get("role") != "user":
            continue  # later tool rounds of a turn; only the first round is replayed
        row["messages"] = prompt
        runs.append(row)
    return runs


# ---------------------------------------------------------------- model call

def call_model(args, model: str, messages: list[dict]) -> dict:
    body = {
        "model": model,
        "messages": messages,
        "temperature": args.temperature,
        "top_p": args.top_p,
    }
    if not args.no_tools:
        body["tools"] = [REPLY_TOOL]
        body["tool_choice"] = "auto"
    req = urllib.request.Request(
        args.base_url.rstrip("/") + "/chat/completions",
        data=json.dumps(body, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json",
                 **({"Authorization": f"Bearer {args.api_key}"} if args.api_key else {})},
    )
    started = time.time()
    try:
        with urllib.request.urlopen(req, timeout=args.timeout) as resp:
            data = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        return {"error": f"HTTP {exc.code}: {exc.read().decode('utf-8', 'replace')[:500]}",
                "seconds": time.time() - started}
    except Exception as exc:  # noqa: BLE001 - report and continue
        return {"error": repr(exc), "seconds": time.time() - started}
    return {"response": data, "seconds": time.time() - started}


def reply_text(result: dict) -> str:
    if "error" in result:
        return f"[error] {result['error']}"
    choice = (result["response"].get("choices") or [{}])[0].get("message", {})
    for call in choice.get("tool_calls") or []:
        fn = call.get("function", {})
        if fn.get("name") != "conversation_reply":
            continue
        try:
            parts = json.loads(fn.get("arguments") or "{}").get("parts") or []
        except json.JSONDecodeError:
            return "[unparsed arguments] " + (fn.get("arguments") or "")
        rendered = []
        for p in parts:
            kind, text = p.get("type"), (p.get("text") or "").strip()
            rendered.append({"speech": text, "action": f"（{text}）", "thought": f"〔心声：{text}〕"}.get(kind, text))
        return "\n".join(rendered)
    calls = [c.get("function", {}).get("name") for c in choice.get("tool_calls") or []]
    text = (choice.get("content") or "").strip()
    if calls:
        text = f"[called {', '.join(calls)}] {text}".strip()
    return text or "[empty]"


# ---------------------------------------------------------------- metrics

def grams(text: str, n: int) -> set[str]:
    text = re.sub(r"\s+", "", text)
    return {text[i:i + n] for i in range(len(text) - n + 1)}


def similarity(a: str, b: str) -> float:
    ga, gb = grams(a, 2), grams(b, 2)
    if not ga or not gb:
        return 0.0
    return len(ga & gb) / len(ga | gb)


ECHO_N = 3
STOP = re.compile(r"[\s#\-:：，。、；;,.（）()\[\]【】\"'“”0-9a-zA-Z_]")


def echoes(reply: str, removed: list[str]) -> bool:
    source = set()
    for block in removed:
        body = "\n".join(l for l in block.split("\n") if not l.lstrip().startswith("#"))
        source |= grams(STOP.sub("", body), ECHO_N)
    return bool(source & grams(STOP.sub("", reply), ECHO_N))


def mean(values):
    values = list(values)
    return sum(values) / len(values) if values else float("nan")


# ---------------------------------------------------------------- main

def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("runs", type=Path, help="JSONL exported with inner_life_ablation_export.sql")
    ap.add_argument("--base-url", default=os.environ.get("OPENAI_BASE_URL", "http://127.0.0.1:11234/v1"))
    ap.add_argument("--api-key", default=os.environ.get("OPENAI_API_KEY", ""))
    ap.add_argument("--model", default="", help="override the model id recorded with each run")
    ap.add_argument("--variants", default="full,bare")
    ap.add_argument("--samples", type=int, default=12)
    ap.add_argument("--repeats", type=int, default=3)
    ap.add_argument("--temperature", type=float, default=0.8)
    ap.add_argument("--top-p", type=float, default=0.9)
    ap.add_argument("--timeout", type=float, default=300)
    ap.add_argument("--no-tools", action="store_true", help="ask for plain text instead of the conversation_reply tool")
    ap.add_argument("--include-empty", action="store_true", help="also replay turns that have none of the sections")
    ap.add_argument("--seed", type=int, default=7)
    ap.add_argument("--out", type=Path, default=None)
    args = ap.parse_args()

    variants = [v.strip() for v in args.variants.split(",") if v.strip()]
    unknown = [v for v in variants if v not in VARIANTS]
    if unknown or "full" not in variants or len(variants) < 2:
        ap.error(f"--variants must include full plus at least one of {sorted(VARIANTS)}; unknown: {unknown}")

    runs = load_runs(args.runs)
    if not runs:
        print("no replayable first-round chat turns in the export", file=sys.stderr)
        return 1

    # coverage: how often do the sections exist at all in real turns?
    coverage = {name: 0 for name in sorted(GOAL_HEADINGS | SELF_HEADINGS)}
    sizes_by_run = []
    for run in runs:
        sizes = sections_present(run["messages"])
        sizes_by_run.append(sizes)
        for name, size in sizes.items():
            coverage[name] += 1 if size else 0
    candidates = [r for r, s in zip(runs, sizes_by_run) if args.include_empty or any(s.values())]
    random.Random(args.seed).shuffle(candidates)
    chosen = candidates[: args.samples]

    out = args.out or Path(f"ablation-{datetime.now():%Y%m%d-%H%M%S}")
    out.mkdir(parents=True, exist_ok=True)
    raw_path = out / "raw.jsonl"

    print(f"{len(runs)} replayable turns; sections present: {coverage}")
    print(f"replaying {len(chosen)} turns x {len(variants)} variants x {args.repeats} repeats "
          f"= {len(chosen) * len(variants) * args.repeats} calls, sequential")

    results = []  # per sample: {variant: [reply...]}, removed text
    with raw_path.open("w", encoding="utf-8") as raw:
        for i, run in enumerate(chosen, 1):
            base, dropped = clean_history(run["messages"])
            model = args.model or run.get("model_id") or "default"
            sample = {"run": run, "dropped": dropped, "replies": {}, "removed": {}}
            for variant in variants:
                messages, removed = build_variant(base, VARIANTS[variant])
                sample["removed"][variant] = removed
                sample["replies"][variant] = []
                for r in range(args.repeats):
                    res = call_model(args, model, messages)
                    text = reply_text(res)
                    sample["replies"][variant].append(text)
                    raw.write(json.dumps({"run_id": run.get("id"), "variant": variant, "repeat": r,
                                          "model": model, "removed": removed, "reply": text,
                                          "seconds": round(res.get("seconds", 0), 2),
                                          "raw": res.get("response") or res.get("error")},
                                         ensure_ascii=False) + "\n")
                    raw.flush()
                    print(f"  [{i}/{len(chosen)}] {variant} #{r + 1}: {res.get('seconds', 0):.1f}s"
                          f"{'  ERROR' if 'error' in res else ''}")
            results.append(sample)

    write_report(out / "report.md", args, variants, runs, coverage, results)
    print(f"report: {out / 'report.md'}")
    return 0


def write_report(path: Path, args, variants, runs, coverage, results) -> None:
    lines = [f"# Inner-life ablation — {datetime.now():%Y-%m-%d %H:%M}", ""]
    lines += [f"- export: `{args.runs}` — {len(runs)} replayable first-round turns",
              f"- endpoint: `{args.base_url}`, temperature {args.temperature}, top_p {args.top_p}, "
              f"{'plain text' if args.no_tools else 'conversation_reply tool'}",
              f"- replayed: {len(results)} turns × {args.repeats} repeats per variant", "",
              "## How often the sections exist in real turns", "",
              "| section | turns containing it |", "|---|---|"]
    for name, count in coverage.items():
        lines.append(f"| {name} | {count}/{len(runs)} |")
    lines.append("")

    ok = lambda t: not t.startswith("[error]")  # noqa: E731
    lines += ["## Numbers", "",
              "| variant | within (noise) | across vs full | gap | echo full | echo variant |",
              "|---|---|---|---|---|---|"]
    full_within = mean(similarity(a, b) for s in results
                       for a, b in itertools.combinations([t for t in s["replies"]["full"] if ok(t)], 2))
    lines.append(f"| full | {full_within:.3f} | – | – | – | – |")
    for variant in variants:
        if variant == "full":
            continue
        within = mean(similarity(a, b) for s in results
                      for a, b in itertools.combinations([t for t in s["replies"][variant] if ok(t)], 2))
        across = mean(similarity(a, b) for s in results
                      for a in s["replies"]["full"] if ok(a)
                      for b in s["replies"][variant] if ok(b))
        noise = mean([full_within, within])
        echo_full = mean(echoes(t, s["removed"][variant]) for s in results
                         if s["removed"][variant] for t in s["replies"]["full"] if ok(t))
        echo_var = mean(echoes(t, s["removed"][variant]) for s in results
                        if s["removed"][variant] for t in s["replies"][variant] if ok(t))
        lines.append(f"| {variant} | {within:.3f} | {across:.3f} | {noise - across:+.3f} | "
                     f"{echo_full:.0%} | {echo_var:.0%} |")
    lines += ["", "gap ≈ 0 and echo full ≈ echo variant → the removed sections do not shape the reply.", ""]

    kinds = sorted({s["run"].get("kind") for s in results if s["run"].get("kind")})
    if kinds:
        lines += ["## By scenario kind", "",
                  "| kind | variant | gap | echo full | echo variant |", "|---|---|---|---|---|"]
        for kind in kinds:
            group = [s for s in results if s["run"].get("kind") == kind]
            fw = mean(similarity(a, b) for s in group
                      for a, b in itertools.combinations([t for t in s["replies"]["full"] if ok(t)], 2))
            for variant in variants:
                if variant == "full":
                    continue
                vw = mean(similarity(a, b) for s in group
                          for a, b in itertools.combinations([t for t in s["replies"][variant] if ok(t)], 2))
                ac = mean(similarity(a, b) for s in group for a in s["replies"]["full"] if ok(a)
                          for b in s["replies"][variant] if ok(b))
                ef = mean(echoes(t, s["removed"][variant]) for s in group
                          if s["removed"][variant] for t in s["replies"]["full"] if ok(t))
                ev = mean(echoes(t, s["removed"][variant]) for s in group
                          if s["removed"][variant] for t in s["replies"][variant] if ok(t))
                lines.append(f"| {kind} | {variant} | {mean([fw, vw]) - ac:+.3f} | {ef:.0%} | {ev:.0%} |")
        lines += ["", "goal / self scenarios give the sections an opening; neutral ones show whether they leak in where they should not.", ""]

    lines.append("## Turns")
    for n, s in enumerate(results, 1):
        run = s["run"]
        last_user = content_text(run["messages"][-1].get("content")).strip()
        kind = f" [{run['kind']}]" if run.get("kind") else ""
        lines += ["", f"### {n}. `{run.get('id')}`{kind} — {run.get('created_at', '')}", "",
                  f"**User (last message, may include the runtime context):**", "",
                  "```", last_user[-800:], "```"]
        if s["dropped"]:
            lines.append(f"_({s['dropped']} tool messages dropped from history for replay)_")
        removed = s["removed"].get(variants[-1]) or []
        if removed:
            lines += ["", f"**Removed in `{variants[-1]}`:**", "", "```", "\n\n".join(removed)[:1500], "```"]
        for variant in variants:
            lines += ["", f"**{variant}**", ""]
            for k, text in enumerate(s["replies"][variant], 1):
                lines.append(f"{k}. " + text.replace("\n", " / "))
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")


if __name__ == "__main__":
    sys.exit(main())
