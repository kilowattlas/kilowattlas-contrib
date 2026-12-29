#!/usr/bin/env python3
"""
Checks the registry (registry.yaml and one file per country in countries/)
and writes what is made from it.

    python tools/build.py           # check, and write COVERAGE.md
    python tools/build.py --check   # write nothing; fail if COVERAGE.md is stale
    python tools/build.py --site DIR   # also write the status page, DIR/index.html, and its map, DIR/status.svg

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
@font-face{font-family:Lexend;src:url(lexend-latin-wght-normal.woff2) format("woff2");font-weight:100 900;font-display:swap}
:root{color-scheme:light;--bg:linear-gradient(135deg,#e0f2fe 0%,#f0f9ff 50%,#dbeafe 100%);--card:rgba(255,255,255,.78);--line:rgba(147,197,253,.5);
--fg:#0c4a6e;--fg2:#075985;--dim:#55677a;--accent:#0284c7;--accent2:#0369a1;--on:#fff;--row:rgba(224,242,254,.7);--shadow:0 8px 32px rgba(12,74,110,.10);
--sea:#cfe6f7;--land:#eef4f9;--edge:#8fb3cf;--l0:#fff;--l1:#c9f2d9;--l2:#86dfae;--l3:#3fc486;--l4:#0d9a61;--l5:#06603f;--yes:#0d9a61}
@media(prefers-color-scheme:dark){:root{color-scheme:dark;--bg:linear-gradient(135deg,#0a1628 0%,#050d1a 50%,#0d1b2a 100%);--card:rgba(26,41,66,.85);--line:rgba(59,130,246,.3);
--fg:#f0f9ff;--fg2:#93c5fd;--dim:#9fb0c3;--accent:#3b82f6;--accent2:#60a5fa;--on:#fff;--row:rgba(59,130,246,.14);--shadow:0 8px 32px rgba(0,0,0,.4);
--sea:#0b1a2e;--land:#13233a;--edge:#3b5878;--l0:#2c4466;--l1:#14532d;--l2:#15803d;--l3:#22a455;--l4:#4ade80;--l5:#bbf7d0;--yes:#4ade80}}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;min-height:100vh;background:var(--bg) fixed;color:var(--fg);font:15px/1.55 Lexend,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
a{color:var(--accent);text-decoration:none}
a:hover{text-decoration:underline}
a:focus-visible,.btn:focus-visible{outline:3px solid var(--accent);outline-offset:2px}
.top{max-width:1180px;margin:0 auto;padding:18px 20px 0;display:flex;align-items:center;justify-content:space-between;gap:12px}
.brand{font-weight:700;font-size:18px;color:var(--fg)}
.brand span{font-weight:400;color:var(--dim)}
.top nav a{margin-left:18px;font-weight:500}
main{max-width:1180px;margin:0 auto;padding:20px 20px 64px}
h1{font-size:clamp(26px,4vw,36px);line-height:1.15;margin:14px 0 8px}
h2{font-size:17px;margin:0 0 12px}
p{margin:0 0 14px}
.lead{color:var(--fg2);max-width:680px;font-size:16px}
.btn{display:inline-block;margin:4px 10px 6px 0;padding:10px 18px;border-radius:12px;font-weight:600;border:1px solid var(--line);background:var(--card);color:var(--fg)}
.btn.primary{background:var(--accent);border-color:var(--accent);color:var(--on)}
.btn:hover{text-decoration:none;border-color:var(--accent)}
.card{background:var(--card);border:1px solid var(--line);border-radius:18px;box-shadow:var(--shadow);padding:18px}
.grid{display:grid;grid-template-columns:minmax(0,1.7fr) minmax(260px,1fr);gap:18px;margin-top:20px}
.map svg{display:block;width:100%;height:auto;border-radius:12px;background:var(--sea)}
.map .nb{fill:var(--land);stroke:var(--edge);stroke-width:.4;stroke-opacity:.5}
.map a path,.map a circle{stroke:var(--edge);stroke-width:.7;stroke-linejoin:round;transition:stroke-width .12s}
.map a:hover path,.map a:hover circle,.map a:focus path,.map a:focus circle{stroke:var(--fg);stroke-width:1.8}
.map a:focus{outline:none}
.l0{fill:var(--l0)}.l1{fill:var(--l1)}.l2{fill:var(--l2)}.l3{fill:var(--l3)}.l4{fill:var(--l4)}.l5{fill:var(--l5)}
.key{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px;margin:12px 0 0;padding:0;list-style:none;color:var(--dim);font-size:13px}
.key i,.dot{display:inline-block;width:14px;height:14px;border-radius:4px;border:1px solid var(--edge);vertical-align:-2px;margin-right:5px}
i.l0{background:var(--l0)}i.l1{background:var(--l1)}i.l2{background:var(--l2)}i.l3{background:var(--l3)}i.l4{background:var(--l4)}i.l5{background:var(--l5)}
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
@media(max-width:900px){.grid{grid-template-columns:1fr}}
@media(max-width:760px){
.top nav a:first-child{display:none}
thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
table,tbody,tr,td{display:block}
.table{padding:0;background:none;border:0;box-shadow:none}
tr{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:12px 14px;margin-bottom:12px;display:flex;flex-wrap:wrap;gap:8px 12px;align-items:center}
td{padding:0;border:0}
td.n{flex:1}
td.c{flex:1 0 100%;text-align:left;display:flex;justify-content:space-between;font-size:13px;color:var(--dim);border-top:1px solid var(--line);padding-top:6px}
td.c::before{content:attr(data-h)}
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


STATUS_COLOURS = ["#ffffff", "#c9f2d9", "#86dfae", "#3fc486", "#0d9a61", "#06603f"]


def render_status_svg(shapes, levels):
    """The map as a picture of its own, with its key: what README.md shows."""
    w, h = shapes["width"], shapes["height"]
    out = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h + 44}" font-family="system-ui,-apple-system,Segoe UI,Roboto,sans-serif">',
           "<title>Kilowattlas: level per country</title>",
           f'<rect width="{w}" height="{h + 44}" rx="14" fill="#f0f9ff"/>',
           f'<clipPath id="f"><rect width="{w}" height="{h}" rx="14"/></clipPath>',
           f'<g clip-path="url(#f)"><rect width="{w}" height="{h}" fill="#cfe6f7"/>',
           f'<path d="{shapes["neighbours"]}" fill="#eef4f9" stroke="#8fb3cf" stroke-width=".4" stroke-opacity=".5"/>',
           '<g stroke="#8fb3cf" stroke-width=".7" stroke-linejoin="round">']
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
    out += dots + ["</g></g>", f'<g font-size="17" fill="#0c4a6e"><text x="18" y="{h + 28}">Steps done, of {len(STEPS)}:</text>']
    for i, fill in enumerate(STATUS_COLOURS):
        x = 180 + i * 58
        out.append(f'<rect x="{x}" y="{h + 14}" width="18" height="18" rx="4" fill="{fill}" stroke="#8fb3cf"/>'
                   f'<text x="{x + 25}" y="{h + 28}">{i}</text>')
    out.append(f'<text x="{w - 18}" y="{h + 28}" text-anchor="end" fill="#55677a">kilowattlas.github.io/kilowattlas-contrib</text></g></svg>')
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
        cells = "".join(f'<td class="c" data-h="{e(h)}"><span class="{"yes" if s[k] else "no"}">{"✓" if s[k] else "–"}</span></td>'
                        for k, h, _ in STEPS)
        step = next_step(c, s)
        todo = (f'<span class="next">{e(step[0])}</span><span class="act">'
                f'<a href="{REPO_URL}/edit/main/{file}">Edit {code.lower()}.yaml</a>'
                f'<a href="{REPO_URL}/blob/main/{step[1]}">How to do it</a></span>' if step
                else f'<span class="next">Complete</span><span class="act"><a href="{REPO_URL}/blob/main/{file}">See {code.lower()}.yaml</a></span>')
        who = ", ".join(f'<a href="https://github.com/{e(u)}">@{e(u)}</a>' for u in c.get("contributors") or [])
        body.append(
            f'<tr id="{code.lower()}"><td class="n"><span class="name">{e(name)}</span><span class="code">{code}</span></td>'
            f'<td class="lvl"><i class="dot l{level}"></i>{level} / {n}</td>'
            f'{cells}<td class="t">{todo}</td><td class="w who">{who}</td></tr>')
    heads = "".join(f'<th class="c">{e(h)}</th>' for _, h, _ in STEPS)
    ladder = "".join(
        f'<li><b><span>{e(h)}</span><span>{count[k]} / {len(countries)}</span></b><small>{e(d)}</small>'
        f'<div class="bar"><i style="width:{count[k] * 100 / len(countries):.0f}%"></i></div></li>' for k, h, d in STEPS)
    key = "".join(f'<li><i class="l{i}"></i>{i}</li>' for i in range(n + 1))
    card = (f'<section class="card map"><h2>Level per country</h2>{render_map(shapes, levels, names)}'
            f'<ul class="key"><li>Steps done:</li>{key}<li>Click a country to see its row.</li></ul></section>') if shapes else ""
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
<header class="top"><a class="brand" href="https://kilowattlas.com">Kilowattlas <span>open data</span></a>
<nav><a href="https://kilowattlas.com">The live map</a><a href="{REPO_URL}">GitHub</a></nav></header>
<main>
<h1>Status per country</h1>
<p class="lead">Kilowattlas is a live map of Europe's electricity. Here is what it has for each of
{len(countries)} countries, and the next thing each one needs. Know a source for your country? Add it.</p>
<p><a class="btn primary" href="{REPO_URL}/issues/new?template=data-source.yml">Suggest a data source</a><a class="btn" href="{REPO_URL}#three-ways-to-help">Three ways to help</a></p>
<div class="grid">
{card}
<section class="card"><h2>The five steps</h2><ol class="steps">{ladder}</ol>
<p class="note">A country's level is the number of steps it has. Every country's power plants are on the map already, from OpenStreetMap.</p></section>
</div>
<section class="card table">
<table>
<thead><tr><th>Country</th><th>Level</th>{heads}<th>Next step</th><th>Contributors</th></tr></thead>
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
            shapes = europe_map()
            out[os.path.join(args.site, "index.html")] = render_site(countries, head["home"], shapes)
            if shapes:
                out[os.path.join(args.site, "status.svg")] = render_status_svg(shapes, levels_of(countries, head["home"]))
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
