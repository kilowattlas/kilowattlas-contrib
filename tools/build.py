#!/usr/bin/env python3
"""
Checks the registry (registry.yaml and one file per country in countries/)
and writes what is made from it.

    python tools/build.py           # check, and write COVERAGE.md
    python tools/build.py --check   # write nothing; fail if COVERAGE.md is stale

COVERAGE.md is the table of what each country has (README.md says what the
columns mean).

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


def render_coverage(countries, home=None):
    mark = {True: "yes", False: "–"}
    rows = ["<!-- Written by tools/build.py. Do not edit. -->",
            "# Coverage", "",
            "What each country has. The columns are explained in [README.md](README.md).", "",
            "| Country | Production per zone | Real time | National plant register | Measured per plant | Capacity per municipality |",
            "|---|---|---|---|---|---|"]
    count = {"production": 0, "realtime": 0, "register": 0, "measured": 0, "municipal": 0}
    for code in sorted(countries):
        s = steps(countries[code], home)
        for k in count:
            count[k] += s[k]
        rows.append(f"| {code} | {mark[s['production']]} | {mark[s['realtime']]} | {mark[s['register']]} | {mark[s['measured']]} | {mark[s['municipal']]} |")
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
    args = ap.parse_args()
    try:
        out = outputs(countries_json=args.countries_json, frontend_json=args.frontend_json)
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
