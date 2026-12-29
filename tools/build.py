#!/usr/bin/env python3
"""
Checks the registry (registry.yaml and one file per country in countries/)
and writes what is made from it.

    python tools/build.py           # check, and write COVERAGE.md
    python tools/build.py --check   # write nothing; fail if COVERAGE.md is stale
    python tools/build.py --site DIR   # also write the status page, DIR/index.html

COVERAGE.md is the table of what each country has. The status page is the same
table for a browser, with each country's next step; the pages workflow
publishes it, and it is not committed.

A program that reads the registry can have it as JSON:

    python tools/build.py --countries-json PATH   # the countries besides the home country
    python tools/build.py --frontend-json PATH    # the countries with production, for an interface

A country with `files` is one with production on the map (the JSON's
`countries`); one without is drawn on the map only (`map_only`). The home
country has a file like the others and production of its own; it is left out
of the countries JSON, whose readers have its data in tables of their own, and
comes first in the frontend JSON. `view` and a zone's `city` go to the
frontend JSON only, and so do every country's `contributors`, whom the
interface names where it shows the country; `sources`, `plant_measurements`
and `municipal_capacity` (the name of the country's fetcher of capacity per
municipality, in sources/municipal_capacity.go) are the registry's own, but
for the publisher of the capacity per municipality (`sources.municipal_capacity`),
which goes to the frontend JSON to be credited.
"""

import argparse
import glob
import html
import json
import os
import re
import sys

import yaml

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REGISTRY = REPO
WRITTEN = "Written from the registry by tools/build.py. Do not edit: change the country's file in countries/."

COUNTRY_KEYS = ["code", "name", "name_sv", "time_zone", "files", "zones", "unit_data", "realtime", "osm"]
MAP_ONLY_KEYS = ["code", "zones", "municipality_level"]
ZONE_KEYS = ["code", "eic", "sync_area", "counties"]
ZONE_FRONTEND_ONLY = {"city"}
FRONTEND_ONLY = {"view"}
REGISTRY_ONLY = {"sources", "plant_measurements", "municipal_capacity"}
# Goes to the frontend JSON: the interface names the country's contributors.
CREDIT = {"contributors"}
# A GitHub user name. The interface makes a link of it, so nothing else gets through.
GITHUB_USER = re.compile(r"[A-Za-z0-9](?:-?[A-Za-z0-9]){0,38}")
REUSE = {"free", "owner_consent"}
REPO_URL = "https://github.com/kilowattlas/kilowattlas-contrib"
# The steps of the coverage table, in order: key, heading, what it means.
STEPS = [
    ("production", "Production per zone", "Hourly production per bidding zone and kind is on the map."),
    ("realtime", "Real time", "A national source gives production within minutes."),
    ("register", "National plant register", "An official list of the country's plants is on record."),
    ("measured", "Measured per plant", "Measured output of single plants may be shown."),
    ("municipal", "Capacity per municipality", "Installed solar capacity per municipality is on the map."),
]


class RegistryError(Exception):
    pass


def load(registry=REGISTRY):
    """(the registry file, the countries by code)."""
    with open(os.path.join(registry, "registry.yaml"), encoding="utf-8") as fh:
        head = yaml.safe_load(fh)
    countries = {}
    for path in sorted(glob.glob(os.path.join(registry, "countries", "*.yaml"))):
        with open(path, encoding="utf-8") as fh:
            c = yaml.safe_load(fh)
        check(c, path, head["home"])
        countries[c["code"]] = c
    if head["home"] not in countries:
        raise RegistryError(f"the home country {head['home']} has no file in the registry")
    return head, countries


def has_production(c, home):
    """Whether the country's production is on the map: it has files, or is the home country."""
    return "files" in c or c["code"] == home


def check(c, path, home):
    name = os.path.basename(path)
    code = c.get("code") if isinstance(c, dict) else None
    # YAML reads a bare NO as false: the code is written in quotes.
    if not isinstance(code, str) or not re.fullmatch(r"[A-Z]{2}", code):
        raise RegistryError(f"{name}: code must be two capital letters in quotes, got {code!r}")
    if name != code.lower() + ".yaml":
        raise RegistryError(f"{name}: the file of {code} is {code.lower()}.yaml")
    known = set(COUNTRY_KEYS) | set(MAP_ONLY_KEYS) | FRONTEND_ONLY | REGISTRY_ONLY | CREDIT
    unknown = sorted(set(c) - known)
    if unknown:
        raise RegistryError(f"{name}: unknown keys {unknown}")
    if not isinstance(c.get("zones"), list):
        raise RegistryError(f"{name}: zones must be a list (empty for a country without a bidding zone)")
    for z in c["zones"]:
        if not isinstance(z.get("code"), str):
            raise RegistryError(f"{name}: a zone's code must be text, got {z.get('code')!r}")
        extra = sorted(set(z) - set(ZONE_KEYS) - ZONE_FRONTEND_ONLY)
        if extra:
            raise RegistryError(f"{name}: zone {z['code']}: unknown keys {extra}")
    if code == home and "files" in c:
        raise RegistryError(f"{name}: the home country has tables and files of its own, and no files here")
    if has_production(c, home):
        needed = ["name", "time_zone", "view"] + (["unit_data"] if "files" in c else [])
        for key in needed:
            if key not in c:
                raise RegistryError(f"{name}: a country with production needs {key}")
        v = c["view"]
        if not (isinstance(v, list) and len(v) == 2 and all(isinstance(p, list) and len(p) == 2 for p in v)
                and v[0][0] < v[1][0] and v[0][1] < v[1][1]):
            raise RegistryError(f"{name}: view is [[west, south], [east, north]]")
        if not c["zones"]:
            raise RegistryError(f"{name}: a country with production needs a bidding zone")
        for z in c["zones"]:
            if not z.get("eic") or not z.get("sync_area"):
                raise RegistryError(f"{name}: zone {z['code']} needs eic and sync_area")
    names = c.get("contributors") or []
    if not isinstance(names, list) or not all(isinstance(n, str) and GITHUB_USER.fullmatch(n) for n in names):
        raise RegistryError(f"{name}: contributors is a list of GitHub user names, without @")
    if len(set(n.lower() for n in names)) != len(names):
        raise RegistryError(f"{name}: a contributor is listed twice")
    if "municipal_capacity" in c:
        # The figures are shown again, so their licence is on record before they are fetched.
        fetcher, source = c["municipal_capacity"], (c.get("sources") or {}).get("municipal_capacity") or {}
        if not isinstance(fetcher, str) or not re.fullmatch(r"[a-z][a-z0-9_]*", fetcher):
            raise RegistryError(f"{name}: municipal_capacity is the name of a fetcher in sources/, got {fetcher!r}")
        for key in ("name", "url", "licence"):
            if not source.get(key):
                raise RegistryError(f"{name}: municipal_capacity needs sources.municipal_capacity.{key}")
    for m in c.get("plant_measurements") or []:
        if not m.get("source") or m.get("reuse") not in REUSE:
            raise RegistryError(f"{name}: a plant_measurements entry needs source and reuse ({', '.join(sorted(REUSE))})")


def ordered(d, keys):
    return {k: d[k] for k in keys if k in d}


def zones(c):
    return [ordered(z, ZONE_KEYS) for z in c["zones"]]


def build(head, countries):
    """The countries besides the home country, as JSON."""
    home = head["home"]
    full, map_only = [], []
    for code in in_order(head, countries):
        c = countries[code]
        if code == home:
            continue
        if "files" in c:
            full.append({**ordered(c, COUNTRY_KEYS), "zones": zones(c)})
        else:
            map_only.append({**ordered(c, MAP_ONLY_KEYS), "zones": zones(c)})
    return {"_doc": head.get("doc", WRITTEN), "home": home, "countries": full, "map_only": map_only}


def in_order(head, countries):
    """The codes: those of the registry's order first, the rest by code."""
    first = [code for code in head.get("order", []) if code in countries]
    return first + sorted(code for code in countries if code not in first)


def build_frontend(head, countries):
    """The content of the frontend's file: the countries with production, the home country first."""
    home = head["home"]
    codes = [home] + [code for code in in_order(head, countries) if code != home and "files" in countries[code]]
    out = []
    for code in codes:
        c = countries[code]
        zs = []
        for z in c["zones"]:
            zone = {"code": z["code"], "syncArea": z["sync_area"]}
            if z.get("city"):
                zone["city"] = z["city"]
            zs.append(zone)
        out.append({"code": code, "name": c["name"], "timeZone": c["time_zone"], "view": c["view"], "zones": zs})
    # Every country's contributors, those drawn on the map only as well: the
    # interface names them wherever it shows a country.
    credit = {code: countries[code]["contributors"] for code in sorted(countries) if countries[code].get("contributors")}
    # Who publishes each country's capacity per municipality: the interface
    # credits the publisher where it shows the figures, as the licences ask.
    municipal = {code: ordered(countries[code]["sources"]["municipal_capacity"], ["name", "url", "licence"])
                 for code in sorted(countries) if countries[code].get("municipal_capacity")}
    return {"_doc": WRITTEN, "home": home, "countries": out, "contributors": credit, "municipalCapacity": municipal}


def render_json(data):
    return json.dumps(data, indent=2, ensure_ascii=False) + "\n"


def measured(c):
    """The sources of measured output per plant that may be shown: free to
    re-use, or with the owner's consent on record."""
    return [m for m in c.get("plant_measurements") or [] if m["reuse"] == "free" or m.get("consent")]


def steps(c, home=None):
    """What the country has, column by column of the coverage table."""
    return {
        "production": has_production(c, home),
        "realtime": bool(c.get("realtime")),
        "register": "plant_register" in (c.get("sources") or {}),
        "measured": bool(measured(c)),
        "municipal": bool(c.get("municipal_capacity")),
    }


def label(c):
    """The country as the tables name it."""
    return f"{c['name']} ({c['code']})" if c.get("name") else c["code"]


def next_step(c, s):
    """(what to do next for the country, the page that says how), or None."""
    if any(not z.get("eic") or not z.get("sync_area") for z in c["zones"]):
        return "Add the zone's EIC code and synchronous area", "docs/country-file.md"
    if c["zones"] and not s["realtime"]:
        return "Find a national real-time source", "docs/fetchers.md"
    if not s["register"]:
        return "Find the national plant register", "docs/country-file.md"
    if not s["municipal"]:
        return "Find solar capacity per municipality", "docs/municipal-capacity.md"
    if not s["measured"]:
        return "Find measured output per plant, free to show", "docs/country-file.md"
    return None


SITE_STYLE = """
:root{color-scheme:light dark;--bg:#fff;--fg:#1c2024;--dim:#5f6b76;--line:#dfe3e7;--yes:#1a7f4b;--bar:#e8ecef;--link:#0b62c4}
@media(prefers-color-scheme:dark){:root{--bg:#12161a;--fg:#e6e9ec;--dim:#98a3ad;--line:#2a3138;--yes:#4cc38a;--bar:#232a31;--link:#6cb0ff}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:1080px;margin:0 auto;padding:32px 20px 64px}
h1{font-size:26px;margin:0 0 6px}
p{margin:0 0 14px}
.lead{color:var(--dim);max-width:720px}
a{color:var(--link);text-decoration:none}
a:hover{text-decoration:underline}
.btn{display:inline-block;margin:0 10px 10px 0;padding:7px 14px;border:1px solid var(--line);border-radius:6px;font-weight:600}
.wrap{overflow-x:auto;margin-top:20px}
table{border-collapse:collapse;width:100%;min-width:860px}
th,td{padding:8px 10px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}
th{font-size:12px;font-weight:600;color:var(--dim);position:sticky;top:0;background:var(--bg)}
td.c,th.c{text-align:center}
.yes{color:var(--yes);font-weight:700}
.no{color:var(--dim)}
.code{color:var(--dim);font-size:12px}
.meter{display:inline-block;width:60px;height:8px;border-radius:4px;background:var(--bar);vertical-align:middle;margin-right:8px;overflow:hidden}
.meter i{display:block;height:100%;background:var(--yes)}
dl{display:grid;grid-template-columns:max-content 1fr;gap:4px 16px;margin:28px 0 0;color:var(--dim);font-size:13px}
dt{font-weight:600;color:var(--fg)}
dd{margin:0}
footer{margin-top:28px;color:var(--dim);font-size:13px}
"""


def render_site(countries, home=None):
    """The status page: every country's level, what it has and its next step."""
    e = html.escape
    blob = REPO_URL + "/blob/main/"
    rows, count = [], {k: 0 for k, _, _ in STEPS}
    for code in sorted(countries):
        c = countries[code]
        s = steps(c, home)
        for k in count:
            count[k] += s[k]
        rows.append((-sum(s.values()), c.get("name", code), code, c, s))
    body = []
    for neg, name, code, c, s in sorted(rows, key=lambda r: r[:3]):
        level = -neg
        cells = "".join(f'<td class="c {"yes" if s[k] else "no"}">{"✓" if s[k] else "–"}</td>' for k, _, _ in STEPS)
        step = next_step(c, s)
        todo = f'<a href="{e(blob + step[1])}">{e(step[0])}</a>' if step else "Complete"
        who = ", ".join(f'<a href="https://github.com/{e(n)}">@{e(n)}</a>' for n in c.get("contributors") or [])
        body.append(
            f'<tr><td><a href="{e(blob)}countries/{code.lower()}.yaml">{e(name)}</a> <span class="code">{code}</span></td>'
            f'<td><span class="meter"><i style="width:{level * 100 // len(STEPS)}%"></i></span>{level}/{len(STEPS)}</td>'
            f'{cells}<td>{todo}</td><td>{who}</td></tr>')
    heads = "".join(f'<th class="c">{e(h)}</th>' for _, h, _ in STEPS)
    legend = "".join(f"<dt>{e(h)}</dt><dd>{e(d)} {count[k]} of {len(countries)} countries.</dd>" for k, h, d in STEPS)
    return f"""<!DOCTYPE html>
<!-- {WRITTEN} -->
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kilowattlas: status per country</title>
<meta name="description" content="What Kilowattlas, the live map of Europe's electricity, has for each country, and what is missing.">
<style>{SITE_STYLE}</style>
</head>
<body>
<main>
<h1>Status per country</h1>
<p class="lead"><a href="https://kilowattlas.com">Kilowattlas</a> is a live map of Europe's electricity. This is what it has
for each of {len(countries)} countries, and the next thing each one needs. A country's name opens its file.</p>
<p><a class="btn" href="{REPO_URL}#three-ways-to-help">How to help</a><a class="btn" href="{REPO_URL}/issues/new/choose">Suggest a data source</a></p>
<div class="wrap">
<table>
<thead><tr><th>Country</th><th>Level</th>{heads}<th>Next step</th><th>Contributors</th></tr></thead>
<tbody>
{chr(10).join(body)}
</tbody>
</table>
</div>
<dl>{legend}</dl>
<footer>Every country's power plants are on the map already, from OpenStreetMap. Data and code:
<a href="{REPO_URL}">kilowattlas-contrib</a>, Apache 2.0.</footer>
</main>
</body>
</html>
"""


def render_coverage(countries, home=None):
    mark = {True: "yes", False: "–"}
    rows = ["<!-- Written by tools/build.py. Do not edit. -->",
            "# Coverage", "",
            "What each country has. The same table with each country's next step: "
            "[status page](https://kilowattlas.github.io/kilowattlas-contrib/).", "",
            "| Country | Production per zone | Real time | National plant register | Measured per plant | Capacity per municipality |",
            "|---|---|---|---|---|---|"]
    count = {"production": 0, "realtime": 0, "register": 0, "measured": 0, "municipal": 0}
    for code in sorted(countries):
        s = steps(countries[code], home)
        for k in count:
            count[k] += s[k]
        rows.append(f"| {label(countries[code])} | {mark[s['production']]} | {mark[s['realtime']]} | {mark[s['register']]} | {mark[s['measured']]} | {mark[s['municipal']]} |")
    rows += ["", f"{len(countries)} countries: {count['production']} with production per zone, "
                 f"{count['realtime']} with a real-time source, {count['register']} with a national plant register, "
                 f"{count['measured']} with measured output per plant, "
                 f"{count['municipal']} with capacity per municipality."]
    return "\n".join(rows) + "\n"


def outputs(registry=REGISTRY, countries_json=None, frontend_json=None):
    """The files to write, by path."""
    head, countries = load(registry)
    out = {os.path.join(registry, "COVERAGE.md"): render_coverage(countries, head["home"])}
    if countries_json:
        out[countries_json] = render_json(build(head, countries))
    if frontend_json:
        out[frontend_json] = render_json(build_frontend(head, countries))
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true", help="write nothing; fail if a file is not what the registry gives")
    ap.add_argument("--countries-json", metavar="PATH", help="also write the countries besides the home country as JSON")
    ap.add_argument("--frontend-json", metavar="PATH", help="also write the countries with production as JSON for an interface")
    ap.add_argument("--site", metavar="DIR", help="also write the status page, DIR/index.html")
    args = ap.parse_args()
    try:
        out = outputs(countries_json=args.countries_json, frontend_json=args.frontend_json)
        if args.site:
            head, countries = load()
            os.makedirs(args.site, exist_ok=True)
            out[os.path.join(args.site, "index.html")] = render_site(countries, head["home"])
    except RegistryError as e:
        sys.exit(str(e))
    stale = []
    for path, text in out.items():
        current = open(path, encoding="utf-8").read() if os.path.exists(path) else None
        if current == text:
            continue
        stale.append(os.path.relpath(path, REPO))
        if not args.check:
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(text)
    if args.check and stale:
        sys.exit("stale, run tools/build.py: " + ", ".join(stale))
    print("up to date" if not stale else "wrote " + ", ".join(stale))


if __name__ == "__main__":
    main()
