#!/usr/bin/env python3
"""The agent's catalogue: what the household asked it, put to it again.

Run it whenever the agent's prompt or tools change:

  scripts/agent-catalog.py run [--runs 3] [--only REGEX]   ask the real model
  scripts/agent-catalog.py show [STAMP]                    read the answers
  scripts/agent-catalog.py compare OLD NEW                 what got worse or better
  scripts/agent-catalog.py new                             questions not in it yet

The checks only see what a program can. Whoever changed the agent then reads
every answer and grades each case in runs/<STAMP>-grades.json, as
{"<case id>": {"score": 2, "why": "..."}}: 2 right in every run, 1 right with a
fault or in some runs, 0 wrong in most. A case the checks passed and the reading
did not is a check to tighten in cases.json.

YouTube, Plex, the home's states and the model are the real ones, and so is what
each profile has watched: a question about it is judged against today's history.
Devices are never switched and nothing is written to a conversation.

The questions are the household's own words: data/agent/catalog/, never git.
"""
import argparse, collections, datetime, glob, json, os, pathlib, re, subprocess, sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
HOME = ROOT / "data/agent/catalog"
RUNS = HOME / "runs"


def cases():
    return json.loads((HOME / "cases.json").read_text())


def results(stamp):
    by = collections.OrderedDict()
    for r in json.loads((RUNS / f"{stamp}.json").read_text()):
        by.setdefault(r["id"], []).append(r)
    return by


def latest():
    found = sorted(p.stem for p in RUNS.glob("*.json") if not p.stem.endswith("-grades"))
    return found[-1] if found else sys.exit("no run yet")


def grades(stamp):
    f = RUNS / f"{stamp}-grades.json"
    return json.loads(f.read_text()) if f.exists() else {}


def summary(stamp):
    ran, group = results(stamp), collections.OrderedDict()
    graded = grades(stamp)
    for c in cases():
        if c["id"] in ran:
            g = group.setdefault(c["group"], [0, 0, 0, 0])
            g[0] += sum(not r.get("misses") for r in ran[c["id"]])
            g[1] += len(ran[c["id"]])
            if c["id"] in graded:
                g[2] += graded[c["id"]]["score"]
                g[3] += 2
    print(f"{'group':<14}{'checks':>10}{'grade':>10}")
    total = [sum(v[i] for v in group.values()) for i in range(4)]
    for name, v in [*group.items(), ("all", total)]:
        print(f"{name:<14}{f'{v[0]}/{v[1]}':>10}{f'{v[2]}/{v[3]}' if v[3] else '-':>10}")


def run(a):
    RUNS.mkdir(parents=True, exist_ok=True)
    stamp = datetime.datetime.now().strftime("%Y-%m-%d-%H%M")
    env = {**os.environ, "AGENT_CATALOG": str(HOME), "AGENT_CATALOG_RUNS": str(a.runs),
           "AGENT_CATALOG_ONLY": a.only, "AGENT_CATALOG_OUT": str(RUNS / f"{stamp}.json")}
    done = subprocess.run(["go", "test", "./internal/api", "-count=1", "-timeout", "60m", "-run", "TestAgentCatalog$", "-v"],
                          cwd=ROOT / "services/gateway", env=env)
    if done.returncode:
        sys.exit(done.returncode)
    print(f"\n{stamp}")
    summary(stamp)


def show(a):
    stamp = a.stamp or latest()
    ran, graded = results(stamp), grades(stamp)
    for c in cases():
        if c["id"] not in ran or not re.search(a.only, c["id"] + " " + c["group"]):
            continue
        g = graded.get(c["id"])
        print(f"\n== {c['id']} [{c['group']}] \"{c['stt']}\"" + (f"  grade {g['score']}/2 {g['why']}" if g else ""))
        print(f"   good: {c['good']}")
        for r in ran[c["id"]]:
            print(f"   #{r['run']} {r['seconds']:.1f}s {'MISS ' + '; '.join(r['misses']) if r.get('misses') else 'ok'}")
            print(f"      calls  {' ; '.join(x[:110] for x in r['calls'])}")
            print(f"      says   {r['answer'][:260]}")
            if r.get("opened"):
                print(f"      opens  {r['opened'][:90]}")
            for t in (r.get("cards") or [])[:3]:
                print(f"      card   {t[:90]}")
    print()
    summary(stamp)


def compare(a):
    old, new = results(a.old), results(a.new)
    go, gn = grades(a.old), grades(a.new)
    share = lambda rs: sum(not r.get("misses") for r in rs) / len(rs)
    for c in cases():
        i = c["id"]
        if i not in old or i not in new:
            continue
        o, n = share(old[i]), share(new[i])
        so, sn = go.get(i, {}).get("score"), gn.get(i, {}).get("score")
        if o != n or (so is not None and sn is not None and so != sn):
            word = "WORSE " if n < o or (n == o and sn < so) else "better"
            print(f"{word} {i:<26} checks {o:.0%} -> {n:.0%}  grade {so} -> {sn}  \"{c['stt']}\"")
    for s in (a.old, a.new):
        print(f"\n{s}")
        summary(s)


def new(_):
    """Questions that look spoken and are in no case, the newest last."""
    known = {c["stt"] for c in cases()}
    skipped = HOME / "seen.json"
    known |= set(json.loads(skipped.read_text())) if skipped.exists() else set()
    found = {}
    for f in glob.glob(str(ROOT / "data/agent/conversations/*.json")):
        for r in json.load(open(f)):
            q = r["question"]
            if q not in known and q == q.lower() and " " in q and not re.search(r"[0-9?!.,/]", q):
                found[q] = (r["at"][:16], ",".join(c["name"] for c in r.get("calls") or []), (r.get("answer") or "")[:140])
    for q, (at, calls, answer) in sorted(found.items(), key=lambda x: x[1][0]):
        print(f"{at} | {q} | {calls} | {answer}")


p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
s = p.add_subparsers(required=True)
x = s.add_parser("run"); x.add_argument("--runs", type=int, default=3); x.add_argument("--only", default=""); x.set_defaults(f=run)
x = s.add_parser("show"); x.add_argument("stamp", nargs="?"); x.add_argument("--only", default=""); x.set_defaults(f=show)
x = s.add_parser("compare"); x.add_argument("old"); x.add_argument("new"); x.set_defaults(f=compare)
s.add_parser("new").set_defaults(f=new)
a = p.parse_args()
a.f(a)
