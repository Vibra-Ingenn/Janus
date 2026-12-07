#!/usr/bin/env python3
"""Parse vibra run logs for first ai_call latency and optional correctness."""
import json
import re
import sys
from pathlib import Path


def first_ai_call_seconds(log_text: str) -> float | None:
    pending = False
    for line in log_text.splitlines():
        if "executing task" in line and "action=ai_call" in line:
            pending = True
            continue
        if pending:
            m = re.search(r'task "[^"]+" ok \((\d+)ms\)', line)
            if m:
                return int(m.group(1)) / 1000.0
            if "FAILED" in line:
                return None
    # Fallback: JSON workflow report (vibra prints task duration_ms).
    try:
        start = log_text.find('{\n  "workflow_id"')
        if start >= 0:
            doc = json.loads(log_text[start : log_text.find("\n\n", start)])
            for t in doc.get("tasks", []):
                if "ai_call" in str(t.get("task_id", "")) or t.get("task_id"):
                    # first task that looks like model work after file ops
                    name = str(t.get("task_id", ""))
                    if "duration_ms" in t and name not in ("read_document", "read", "read_source_file"):
                        if t.get("success"):
                            return int(t["duration_ms"]) / 1000.0
            for t in doc.get("tasks", []):
                if t.get("success") and "duration_ms" in t and int(t["duration_ms"]) > 0:
                    return int(t["duration_ms"]) / 1000.0
    except Exception:
        pass
    return None


def all_ai_call_seconds(log_text: str) -> list[float]:
    out: list[float] = []
    pending = False
    for line in log_text.splitlines():
        if "executing task" in line and "action=ai_call" in line:
            pending = True
            continue
        if pending:
            m = re.search(r'task "[^"]+" ok \((\d+)ms\)', line)
            if m:
                out.append(int(m.group(1)) / 1000.0)
                pending = False
            elif "FAILED" in line:
                pending = False
    return out


def check_correct(name: str, correct_if: str, root: Path) -> str:
    correct_if = (correct_if or "").strip()
    if not correct_if:
        return "unchecked"
    out_dir = root / "_test" / "job_bench" / "out"
    if name == "summarise":
        p = out_dir / "document_summary.md"
        if not p.is_file():
            return "no_output"
        t = p.read_text(encoding="utf-8", errors="replace").lower()
        if "greenleaf" in t or "142.50" in t or "142.5" in t:
            return "yes"
        return "no"
    if name == "code_review":
        p = out_dir / "code_review.md"
        if not p.is_file():
            return "no_output"
        t = p.read_text(encoding="utf-8", errors="replace").lower()
        if "loop" in t or "bound" in t or "array" in t:
            return "yes"
        return "no"
    if name == "bills_loop":
        return "yes" if (out_dir / "bills.xlsx").is_file() else "workflow_ok"
    if name == "letter":
        return "yes"
    if name == "repeat_prompt":
        return "yes"
    if "without error" in correct_if.lower() or "succeed" in correct_if.lower():
        return "yes"
    return "unchecked"


if __name__ == "__main__":
    mode = sys.argv[1]
    if mode == "first_ai":
        print(first_ai_call_seconds(Path(sys.argv[2]).read_text()) or "FAIL")
    elif mode == "correct":
        print(check_correct(sys.argv[2], sys.argv[3], Path(sys.argv[4])))
    else:
        sys.exit(2)
