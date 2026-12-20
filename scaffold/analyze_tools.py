# Reads the tool measure's JSON lines and prints the table, every distinct tool site, and the not-held list.
import json, sys, collections
prefix = "github.com/system-inc/adamic/"
units = [json.loads(line) for line in open(sys.argv[1]) if line.strip()]
print("units:", len(units), "errors:", [u["unit"] for u in units if u.get("error")])
for u in units:
    if u.get("error"):
        print("ERROR", u["unit"], u["error"][:300])
print("\nTABLE unit | tool sites | args naming tracked paths: held / not held (tail of those) | unread args | named-tool sites left unread (residue)")
totals = collections.Counter()
distinct = {}
notHeld = {}
for u in sorted(units, key=lambda u: u["unit"]):
    sites = u.get("sites") or []
    counts = collections.Counter()
    for site in sites:
        where = site["Site"]["file"] + ":" + str(site["Site"]["line"])
        key = (where, site["Program"])
        record = distinct.setdefault(key, {"site": site, "units": []})
        record["units"].append(u["unit"])
        for argument in site.get("Arguments") or []:
            kind = argument["Kind"]
            if kind == "unread":
                counts["unread"] += 1
            elif kind in ("file", "directory", "tail"):
                counts["held" if argument["Held"] else "notHeld"] += 1
                if kind == "tail":
                    counts["tail"] += 1
                if not argument["Held"]:
                    entry = notHeld.setdefault((where, site["Program"], argument["Text"]), {"argument": argument, "units": []})
                    entry["units"].append(u["unit"])
    totals["sites"] += len(sites)
    totals["unreadSites"] += u.get("unreadToolSites", 0)
    for name in ("held", "notHeld", "tail", "unread"):
        totals[name] += counts[name]
    if sites or u.get("unreadToolSites"):
        print(f"{u['unit'][len(prefix):]} | {len(sites)} | {counts['held']} / {counts['notHeld']} ({counts['tail']}) | {counts['unread']} | {u.get('unreadToolSites', 0)}")
print("TOTAL (summed over units, a site in many units counted in each):", dict(totals))
print("\nDISTINCT tool sites:", len(distinct))
for (where, program), record in sorted(distinct.items()):
    site = record["site"]
    arguments = []
    for argument in site.get("Arguments") or []:
        mark = {"unread": "?", "word": "", "file": "F", "directory": "D", "tail": "T"}[argument["Kind"]]
        held = "" if argument["Kind"] in ("unread", "word") else ("+" if argument["Held"] else "-")
        arguments.append(f"{mark}{held}{argument['Text'][:60]}")
    print(f"  {where} {program} [{len(record['units'])} units] via {site['Site']['call']} :: {' '.join(arguments)[:400]}")
print("\nNOT HELD:", len(notHeld))
for (where, program, text), entry in sorted(notHeld.items()):
    argument = entry["argument"]
    units = sorted(set(u[len(prefix):] for u in entry["units"]))
    print(f"  {where} {program} {text!r} {argument['Kind']} paths={(argument['Paths'] or [])[:4]}{'...' if len(argument['Paths'] or [])>4 else ''} held {argument['HeldFiles']}/{argument['Files']} note={argument.get('Note','')[:80]} units={len(units)}: {units[:6]}")
