#!/usr/bin/env python3
"""
Checks the registry (registry.yaml and one file per country in countries/)
and writes what is made from it.

    python tools/build.py           # check, and write COVERAGE.md, docs/img/status.svg
                                    # and data/municipal_capacity/README.md
    python tools/build.py --check   # write nothing; fail if either is stale
    python tools/build.py --site DIR   # also write the status page, DIR/index.html

The status page's map is drawn from tools/europe_map.json (tools/europe_map.py
writes it); its font is in tools/site/, which is copied next to the page.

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
import csv
import glob
import html
import json
import os
import re
import shutil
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
    ("zones", "Zone codes", "Every bidding zone has its EIC code and synchronous area: what production per zone is fetched by."),
    ("production", "Production per zone", "Hourly production per bidding zone and kind is on the map."),
    ("realtime", "Real time", "A national source gives production within minutes."),
    ("register", "National plant register", "An official list of the country's plants is on record."),
    ("municipal", "Capacity per municipality", "Installed solar capacity per municipality is on the map."),
    ("measured", "Measured per plant", "Measured output of single plants may be shown."),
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
        "zones": bool(c["zones"]) and all(z.get("eic") and z.get("sync_area") for z in c["zones"]),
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
@font-face{font-family:Lexend;src:url(lexend-latin-wght-normal.woff2) format("woff2");font-weight:100 900;font-display:swap}
:root{color-scheme:light;--bg:linear-gradient(135deg,#e0f2fe 0%,#f0f9ff 50%,#dbeafe 100%);--card:rgba(255,255,255,.82);--line:rgba(147,197,253,.5);
--fg:#0c4a6e;--fg2:#075985;--dim:#55677a;--accent:#0284c7;--on:#fff;--row:rgba(224,242,254,.7);--shadow:0 8px 32px rgba(12,74,110,.10);
--sea:#e3f1fb;--land:#d3d8de;--edge:#93a9bd;--l0:#fff;--l1:#f7b9b4;--l2:#e5534b;--l3:#f08a3c;--l4:#f5c542;--l5:#9ccc4a;--l6:#2f9e55;--yes:#2f9e55}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;min-height:100vh;background:var(--bg) fixed;color:var(--fg);font:15px/1.55 Lexend,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
a{color:var(--accent);text-decoration:none}
a:hover{text-decoration:underline}
a:focus-visible,.btn:focus-visible{outline:3px solid var(--accent);outline-offset:2px}
.top{max-width:1180px;margin:0 auto;padding:18px 20px 0;display:flex;align-items:center;justify-content:space-between;gap:12px}
.brand{font-weight:700;font-size:18px;color:var(--fg);display:inline-flex;align-items:center;gap:10px}
.brand:hover{text-decoration:none}
.brand img{border-radius:9px}
.brand span{font-weight:400;color:var(--dim)}
.top nav{display:flex;align-items:center;gap:10px}
.top nav a{font-weight:500}
.btn.gh{display:inline-flex;align-items:center;gap:8px;vertical-align:middle}
.gh svg{width:18px;height:18px;fill:currentColor}
.btn.dark{background:#0c4a6e;border-color:#0c4a6e;color:#fff}
.top .btn{margin:0;padding:8px 14px}
main{max-width:1180px;margin:0 auto;padding:20px 20px 64px}
h1{font-size:clamp(26px,4vw,36px);line-height:1.15;margin:14px 0 8px}
h2{font-size:17px;margin:0 0 12px}
p{margin:0 0 14px}
.lead{color:var(--fg2);max-width:680px;font-size:16px}
.btn{display:inline-block;margin:4px 10px 6px 0;padding:10px 18px;border-radius:12px;font-weight:600;border:1px solid var(--line);background:var(--card);color:var(--fg)}
.btn.primary{background:var(--accent);border-color:var(--accent);color:var(--on)}
.btn:hover{text-decoration:none;border-color:var(--accent)}
.card{background:var(--card);border:1px solid var(--line);border-radius:18px;box-shadow:var(--shadow);padding:18px}
.map{margin-top:18px}
details.card{margin-top:18px}
summary{cursor:pointer;font-weight:600;color:var(--accent)}
details[open] summary{margin-bottom:14px}
.map svg{display:block;width:100%;height:auto;border-radius:12px;background:var(--sea)}
.map .nb{fill:var(--land);stroke:#fff;stroke-width:.5}
.map a path,.map a circle{stroke:var(--edge);stroke-width:.8;stroke-linejoin:round;transition:stroke-width .12s}
.map a:hover path,.map a:hover circle,.map a:focus path,.map a:focus circle{stroke:var(--fg);stroke-width:1.8}
.map a:focus{outline:none}
.l0{fill:var(--l0)}.l1{fill:var(--l1)}.l2{fill:var(--l2)}.l3{fill:var(--l3)}.l4{fill:var(--l4)}.l5{fill:var(--l5)}.l6{fill:var(--l6)}
.key{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px;margin:12px 0 0;padding:0;list-style:none;color:var(--dim);font-size:13px}
.key i,.dot{display:inline-block;width:14px;height:14px;border-radius:4px;border:1px solid rgba(12,74,110,.25);vertical-align:-2px;margin-right:5px}
i.nb{background:var(--land)}i.l0{background:var(--l0)}i.l1{background:var(--l1)}i.l2{background:var(--l2)}i.l3{background:var(--l3)}i.l4{background:var(--l4)}i.l5{background:var(--l5)}i.l6{background:var(--l6)}
.steps{list-style:none;margin:0;padding:0;counter-reset:s}
.steps li{counter-increment:s;padding:10px 0;border-top:1px solid var(--line)}
.steps li:first-child{border-top:0;padding-top:0}
.steps b{display:flex;justify-content:space-between;gap:10px;font-weight:600}
.steps b::before{content:counter(s) ". "}
.steps b span:first-child{flex:1}
.steps small{display:block;color:var(--dim);font-size:13px}
.bar{height:6px;border-radius:3px;background:var(--row);margin-top:6px;overflow:hidden}
.bar i{display:block;height:100%;background:var(--yes);border-radius:3px}
.note{color:var(--dim);font-size:13px;margin:12px 0 0}
.table{margin-top:18px;padding:6px 6px 2px}
table{border-collapse:collapse;width:100%}
th,td{padding:11px 10px;border-bottom:1px solid var(--line);text-align:left;vertical-align:middle}
tbody tr:last-child td{border-bottom:0}
th{font-size:12px;font-weight:600;color:var(--dim);line-height:1.3;vertical-align:bottom}
td.c,th.c{text-align:center}
tr:target td{background:var(--row)}
tr:target td:first-child{box-shadow:inset 4px 0 0 var(--accent)}
tr{scroll-margin-top:12px}
.name{font-weight:600}
.code{color:var(--dim);font-size:12px;font-weight:400;margin-left:4px}
.lvl{white-space:nowrap;font-variant-numeric:tabular-nums}
.yes{color:var(--yes);font-weight:700}
.no{color:var(--dim)}
.next{display:block;margin-bottom:3px}
.act a{display:inline-block;margin-right:12px;font-size:13px;font-weight:500;white-space:nowrap}
.who{font-size:13px}
footer{margin-top:22px;color:var(--dim);font-size:13px}
@media(max-width:760px){
.top nav a:first-child{display:none}
.brand span{display:none}
h1{margin-top:8px}
thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
table,tbody,tr,td{display:block}
.table{padding:0;background:none;border:0;box-shadow:none}
tr{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:12px 14px;margin-bottom:12px;display:flex;flex-wrap:wrap;gap:8px 12px;align-items:center}
td{padding:0;border:0}
td.n{flex:1}
td.t,td.w{flex:1 0 100%}
td.t{border-top:1px solid var(--line);padding-top:8px}
tr:target{border-color:var(--accent);box-shadow:0 0 0 2px var(--accent)}
tr:target td{background:none}
tr:target td:first-child{box-shadow:none}
}
"""


def europe_map():
    """The outlines the status page draws: tools/europe_map.json, or None without it."""
    path = os.path.join(REPO, "tools", "europe_map.json")
    if not os.path.exists(path):
        return None
    with open(path, encoding="utf-8") as fh:
        return json.load(fh)


def render_map(shapes, levels, names):
    """The map as SVG: every country in the colour of its level, linked to its row."""
    e = html.escape
    out = [f'<svg viewBox="0 0 {shapes["width"]} {shapes["height"]}" role="img" aria-label="Map of Europe, each country coloured by its level">',
           f'<path class="nb" d="{shapes["neighbours"]}"/>']
    dots = []
    for code in sorted(levels):
        shape = shapes["countries"].get(code)
        if not shape:
            continue
        title = f"<title>{e(names[code])}: level {levels[code]} of {len(STEPS)}</title>"
        link = f'<a href="#{code.lower()}" class="l{levels[code]}">{title}'
        if shape["d"]:
            out.append(f'{link}<path d="{shape["d"]}"/></a>')
        if "dot" in shape:
            # Too small to see or to hit: a dot on top of the rest.
            dots.append(f'{link}<circle cx="{shape["dot"][0]}" cy="{shape["dot"][1]}" r="5"/></a>')
    return "\n".join(out + dots + ["</svg>"])


def levels_of(countries, home=None):
    """Every country's level: the number of steps it has."""
    return {code: sum(steps(c, home).values()) for code, c in countries.items()}


STATUS_COLOURS = ["#ffffff", "#f7b9b4", "#e5534b", "#f08a3c", "#f5c542", "#9ccc4a", "#2f9e55"]
OUTSIDE_COLOUR = "#d3d8de"


def render_status_svg(shapes, levels):
    """The map as a picture of its own, with its key: what README.md shows."""
    w, h = shapes["width"], shapes["height"]
    out = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h + 44}" font-family="system-ui,-apple-system,Segoe UI,Roboto,sans-serif">',
           "<title>Kilowattlas: level per country</title>",
           f'<rect width="{w}" height="{h + 44}" rx="14" fill="#f0f9ff"/>',
           f'<clipPath id="f"><rect width="{w}" height="{h}" rx="14"/></clipPath>',
           f'<g clip-path="url(#f)"><rect width="{w}" height="{h}" fill="#e3f1fb"/>',
           f'<path d="{shapes["neighbours"]}" fill="{OUTSIDE_COLOUR}" stroke="#fff" stroke-width=".5"/>',
           '<g stroke="#93a9bd" stroke-width=".8" stroke-linejoin="round">']
    dots = []
    for code in sorted(levels):
        shape = shapes["countries"].get(code)
        if not shape:
            continue
        fill = STATUS_COLOURS[levels[code]]
        if shape["d"]:
            out.append(f'<path d="{shape["d"]}" fill="{fill}"/>')
        if "dot" in shape:
            dots.append(f'<circle cx="{shape["dot"][0]}" cy="{shape["dot"][1]}" r="5" fill="{fill}"/>')
    out += dots + ["</g></g>", f'<g font-size="17" fill="#0c4a6e"><text x="18" y="{h + 28}">Level:</text>']
    for i, fill in enumerate(STATUS_COLOURS):
        x = 84 + i * 52
        out.append(f'<rect x="{x}" y="{h + 14}" width="18" height="18" rx="4" fill="{fill}" stroke="#93a9bd"/>'
                   f'<text x="{x + 25}" y="{h + 28}">{i}</text>')
    x = 84 + len(STATUS_COLOURS) * 52 + 16
    out.append(f'<rect x="{x}" y="{h + 14}" width="18" height="18" rx="4" fill="{OUTSIDE_COLOUR}"/>'
               f'<text x="{x + 25}" y="{h + 28}">Outside Europe: coming soon</text></g></svg>')
    return "\n".join(out) + "\n"


def render_site(countries, home=None, shapes=None):
    """The status page: a map and a table of every country's level, what it has and its next step."""
    e = html.escape
    n = len(STEPS)
    rows, count, levels, names = [], {k: 0 for k, _, _ in STEPS}, {}, {}
    for code in sorted(countries):
        c = countries[code]
        s = steps(c, home)
        for k in count:
            count[k] += s[k]
        levels[code], names[code] = sum(s.values()), c.get("name", code)
        rows.append((-levels[code], names[code], code, c, s))
    body = []
    for neg, name, code, c, s in sorted(rows, key=lambda r: r[:3]):
        level, file = -neg, f"countries/{code.lower()}.yaml"
        has = ", ".join(h for k, h, _ in STEPS if s[k]) or "none of the steps yet"
        step = next_step(c, s)
        todo = (f'<span class="next">{e(step[0])}</span><span class="act">'
                f'<a href="{REPO_URL}/edit/main/{file}">Edit {code.lower()}.yaml</a>'
                f'<a href="{REPO_URL}/blob/main/{step[1]}">How to do it</a></span>' if step
                else f'<span class="next">Complete</span><span class="act"><a href="{REPO_URL}/blob/main/{file}">See {code.lower()}.yaml</a></span>')
        who = ", ".join(f'<a href="https://github.com/{e(u)}">@{e(u)}</a>' for u in c.get("contributors") or [])
        body.append(
            f'<tr id="{code.lower()}"><td class="n"><span class="name">{e(name)}</span><span class="code">{code}</span></td>'
            f'<td class="lvl" title="Has: {e(has)}"><i class="dot l{level}"></i>{level} / {n}</td>'
            f'<td class="t">{todo}</td><td class="w who">{who}</td></tr>')
    icon = ('<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 '
            '0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 '
            '1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 '
            '7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 '
            '0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8z"/></svg>')
    ladder = "".join(
        f'<li><b><span>{e(h)}</span><span>{count[k]} / {len(countries)}</span></b><small>{e(d)}</small>'
        f'<div class="bar"><i style="width:{count[k] * 100 / len(countries):.0f}%"></i></div></li>' for k, h, d in STEPS)
    key = "".join(f'<li><i class="l{i}"></i>{i}</li>' for i in range(n + 1)) + '<li><i class="nb"></i>Outside Europe: coming soon</li>'
    card = (f'<section class="card map">{render_map(shapes, levels, names)}'
            f'<ul class="key"><li>Level:</li>{key}</ul></section>') if shapes else ""
    return f"""<!DOCTYPE html>
<!-- {WRITTEN} -->
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kilowattlas: status per country</title>
<meta name="description" content="What Kilowattlas, the live map of Europe's electricity, has for each country, and what is missing.">
<link rel="icon" href="logo.png">
<style>{SITE_STYLE}</style>
</head>
<body>
<header class="top"><a class="brand" href="https://app.kilowattlas.com" target="_blank" rel="noopener"><img src="logo.png" alt="" width="36" height="36">Kilowattlas <span>open data</span></a>
<nav><a class="btn" href="https://app.kilowattlas.com" target="_blank" rel="noopener">The live map</a><a class="btn dark gh" href="{REPO_URL}" target="_blank" rel="noopener">{icon}GitHub</a></nav></header>
<main>
<h1>Status per country</h1>
<p class="lead">What Kilowattlas has for each country in Europe, and what it needs next.</p>
<p><a class="btn primary gh" href="{REPO_URL}#three-ways-to-help">{icon}Help on GitHub</a><a class="btn" href="{REPO_URL}#let-your-ai-agent-do-it">Let your AI agent do it</a><a class="btn" href="{REPO_URL}/issues/new?template=data-source.yml">Suggest a data source</a></p>
{card}
<details class="card"><summary>Read more: what the levels mean</summary>
<ol class="steps">{ladder}</ol>
<p class="note">A country's level is the number of steps it has. Every country's power plants are on the map already, from OpenStreetMap.
The full table is in <a href="{REPO_URL}/blob/main/COVERAGE.md">COVERAGE.md</a>.</p></details>
<section class="card table">
<table>
<thead><tr><th>Country</th><th>Level</th><th>Next step</th><th>Contributors</th></tr></thead>
<tbody>
{chr(10).join(body)}
</tbody>
</table>
</section>
<footer>Data and code: <a href="{REPO_URL}">kilowattlas-contrib</a>, Apache 2.0. Outlines: Natural Earth. Font: Lexend, SIL Open Font License.</footer>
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
            "| Country | Level | Zone codes | Production per zone | Real time | National plant register | Capacity per municipality | Measured per plant | Next step |",
            "|---|---|---|---|---|---|---|---|---|"]
    count = {"zones": 0, "production": 0, "realtime": 0, "register": 0, "measured": 0, "municipal": 0}
    for code in sorted(countries):
        s = steps(countries[code], home)
        for k in count:
            count[k] += s[k]
        step = next_step(countries[code], s)
        todo = f"{step[0]} ([how]({step[1]}))" if step else "Complete"
        rows.append(f"| {label(countries[code])} | {sum(s.values())} | {mark[s['zones']]} | {mark[s['production']]} | {mark[s['realtime']]} | "
                    f"{mark[s['register']]} | {mark[s['municipal']]} | {mark[s['measured']]} | {todo} |")
    rows += ["", f"{len(countries)} countries: {count['zones']} with zone codes, {count['production']} with production per zone, "
                 f"{count['realtime']} with a real-time source, {count['register']} with a national plant register, "
                 f"{count['measured']} with measured output per plant, "
                 f"{count['municipal']} with capacity per municipality."]
    return "\n".join(rows) + "\n"


def snapshot_of(path):
    """(municipalities, MW, newest day) of a snapshot file, or None if there is none."""
    if not os.path.exists(path):
        return None
    with open(path, encoding="utf-8", newline="") as fh:
        rows = list(csv.DictReader(fh))
    return (len({r["municipality"] for r in rows}), sum(float(r["mw"]) for r in rows),
            max((r["as_of"] for r in rows), default=""))


def render_snapshot(countries, folder):
    """The table of the snapshot files (data/municipal_capacity/), with each publisher and licence.

    Every country with a fetcher has a row, also before its first file: the
    snapshot workflow writes the file at its next run.
    """
    rows = ["<!-- Written by tools/build.py. Do not edit. -->",
            "# Capacity per municipality: the figures", "",
            "Each country's newest installed capacity per municipality, as its publisher gives it, "
            "summed per municipality where the publisher lists single installations. "
            "Written once a week by the snapshot workflow (`sources/cmd/municipal-snapshot`); "
            "a file's history in git is the country's history.", "",
            "**These files are not under this repository's Apache licence.** Each is its publisher's data, "
            "under the publisher's terms: credit the publisher named here, with the day of the figures, "
            "and say that the figures were summed per municipality.", "",
            "| Country | File | Municipalities | MW | As of | Publisher | Licence |",
            "|---|---|---:|---:|---|---|---|"]
    municipalities = total = files = 0
    for code in sorted(countries):
        c = countries[code]
        if not c.get("municipal_capacity"):
            continue
        source = c["sources"]["municipal_capacity"]
        name = f"{code.lower()}.csv"
        got = snapshot_of(os.path.join(folder, name))
        publisher = f"[{source['name']}]({source['url']})"
        if got is None:
            rows.append(f"| {label(c)} | at the next run | | | | {publisher} | {source['licence']} |")
            continue
        files += 1
        municipalities += got[0]
        total += got[1]
        rows.append(f"| {label(c)} | [{name}]({name}) | {got[0]} | {got[1]:.0f} | {got[2]} | {publisher} | {source['licence']} |")
    rows += ["", f"{files} countries, {municipalities} municipalities, {total:.0f} MW.", "",
             "Columns: `country` (two letters), `municipality` (the country's official code, "
             "see [docs/municipal-capacity.md](../../docs/municipal-capacity.md)), `kind` (`solar`), "
             "`mw` (as the publisher counts it: panels or inverters, the fetcher's first comment says which), "
             "`units` (installations, empty if not published), `as_of` (the day the figures are for).", "",
             "A country whose publisher leaves out a part says so in its publisher's name above."]
    return "\n".join(rows) + "\n"


def outputs(registry=REGISTRY, countries_json=None, frontend_json=None):
    """The files to write, by path."""
    head, countries = load(registry)
    out = {os.path.join(registry, "COVERAGE.md"): render_coverage(countries, head["home"])}
    snapshot = os.path.join(registry, "data", "municipal_capacity")
    if os.path.isdir(snapshot):
        out[os.path.join(snapshot, "README.md")] = render_snapshot(countries, snapshot)
    shapes = europe_map()
    if shapes and os.path.isdir(os.path.join(registry, "docs", "img")):
        # The map README.md shows. Committed, so that it is the README's own
        # version: GitHub keeps a picture from another site for a long time.
        out[os.path.join(registry, "docs", "img", "status.svg")] = render_status_svg(shapes, levels_of(countries, head["home"]))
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
            shapes = europe_map()
            out[os.path.join(args.site, "index.html")] = render_site(countries, head["home"], shapes)
            if not args.check:
                for name in os.listdir(os.path.join(REPO, "tools", "site")):
                    shutil.copy(os.path.join(REPO, "tools", "site", name), args.site)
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
