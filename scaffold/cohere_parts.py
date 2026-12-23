"""cohere_parts.py <records>: says each part of a cohere run by its verdict, with the reason when it couldn't run.

It fails on any finding, on a run with no summary, and on any part that doesn't say pass, even with no finding. The one
part it lets by is Swift's where cohere says its engine isn't there, as on every Linux box, which alone makes cohere
exit 1 on a clean tree.
"""
import json
import sys

findings, summaries, failed = [], 0, []
for line in open(sys.argv[1]):
    if not line.strip():
        continue
    record = json.loads(line)
    if record.get("kind") == "finding":
        findings.append(record)
    if record.get("kind") != "summary":
        continue
    summaries += 1
    label, verdict, gaps = record.get("label"), record.get("verdict"), record.get("gaps") or {}
    engine = gaps.get("engineUnavailable")
    reasons = []
    if engine is not None:
        reasons.append("its engine%s isn't on this box%s" % (
            " " + engine["engine"] if engine.get("engine") else "", ": " + engine["reason"] if engine.get("reason") else ""))
    if record.get("error") and not (engine or {}).get("reason"):
        reasons.append(record["error"])
    if gaps.get("phasesNotRun"):
        reasons.append("never ran " + ", ".join(gaps["phasesNotRun"]))
    for phase in record.get("phases") or []:
        if phase.get("outcome") == "not reached":
            reasons.append("%s not reached%s" % (phase.get("name"), ": " + phase["detail"] if phase.get("detail") else ""))
    swift = record.get("language") == "Swift" or str(label).endswith("(Swift)")
    excused = swift and engine is not None
    if verdict != "pass" and not excused:
        failed.append(label)
        reasons = reasons or ["cohere gives no reason"]
    print("summary:", label, verdict, "findings", record.get("findings"), *(["(" + "; ".join(reasons) + ")"] if reasons else []),
          *(["let by, Swift can't run here"] if verdict != "pass" and excused else []))
print("findings:", len(findings))
for finding in findings[:40]:
    print(finding.get("path"), finding.get("line"), finding.get("rule"), (finding.get("message") or "")[:200])
if not summaries:
    print("FAIL cohere wrote no summary, so it judged nothing")
if failed:
    print("FAIL parts that don't say pass:", ", ".join(map(str, failed)))
sys.exit(1 if findings or failed or not summaries else 0)
