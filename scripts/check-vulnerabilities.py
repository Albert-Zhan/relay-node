#!/usr/bin/env python3
"""Compare binary vulnerability matches with an explicit, version-scoped baseline."""
import argparse
import json
from pathlib import Path


def findings(text):
    decoder = json.JSONDecoder()
    pos, config, sbom = 0, False, False
    matches = set()
    while pos < len(text):
        while pos < len(text) and text[pos].isspace():
            pos += 1
        if pos == len(text):
            break
        item, pos = decoder.raw_decode(text, pos)
        if not isinstance(item, dict):
            raise ValueError("scanner output must contain JSON objects")
        if "config" in item:
            cfg = item["config"]
            config = cfg.get("scanner_name") == "govulncheck" and cfg.get("scan_mode") == "binary" and cfg.get("scan_level") == "symbol"
        sbom = sbom or "SBOM" in item
        finding = item.get("finding")
        if finding:
            trace = finding.get("trace", [])
            # Module/package matches alone are excluded. Package-wide advisories
            # represented by wildcard function names are retained conservatively.
            if trace and trace[0].get("function"):
                frame = trace[0]
                matches.add((finding["osv"], frame["module"], frame["version"]))
    if not config or not sbom:
        raise ValueError("missing binary scanner configuration or SBOM")
    return matches


def load_baseline(path):
    data = json.loads(path.read_text())
    if data.get("schema") != 1 or not isinstance(data.get("findings"), list):
        raise ValueError("invalid vulnerability baseline")
    return {(x["id"], x["module"], x["version"]) for x in data["findings"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", type=Path)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("--update-baseline", action="store_true", help="explicitly record the current linked-symbol matches for review")
    args = parser.parse_args()
    current = findings(args.report.read_text())
    if args.update_baseline:
        data = {"schema": 1, "scope": "Known linked-symbol matches, not proof of runtime reachability; see security/README.md.",
                "findings": [dict(id=i, module=m, version=v) for i, m, v in sorted(current)]}
        args.baseline.parent.mkdir(parents=True, exist_ok=True)
        args.baseline.write_text(json.dumps(data, indent=2) + "\n")
        print(f"Recorded {len(current)} version-scoped matches; review the baseline diff before committing.")
        return 0
    baseline = load_baseline(args.baseline)
    new = current - baseline
    print(f"Linked-symbol matches: {len(current)}; new: {len(new)}; no longer present: {len(baseline - current)}")
    for i, m, v in sorted(new):
        print(f"NEW {i}: {m}@{v} https://pkg.go.dev/vuln/{i}")
    return 1 if new else 0


if __name__ == "__main__":
    raise SystemExit(main())
