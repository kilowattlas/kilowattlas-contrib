#!/usr/bin/env python3
"""
Writes tools/europe_map.json, the outlines the status page draws its map from.

    python tools/europe_map.py ne_50m_admin_0_countries.geojson

The input is Natural Earth's 1:50m countries (public domain,
https://www.naturalearthdata.com), as GeoJSON. Run it again only when a
country is added to countries/ or the outlines change. The outlines are
projected (Lambert azimuthal equal-area, centred on 52 N 10 E) and rounded to
the map's own units, so the page needs no map library.
"""
import glob
import json
import math
import os
import sys

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LAT0, LON0 = math.radians(52), math.radians(10)
WINDOW = (-26, 33, 46, 72)      # west, south, east, north: the polygons kept
WIDTH = 1000
SMALL = 60                      # a country smaller than this, in square units, gets a dot too


def project(lon, lat):
    lam, phi = math.radians(lon) - LON0, math.radians(lat)
    k = math.sqrt(2 / (1 + math.sin(LAT0) * math.sin(phi) + math.cos(LAT0) * math.cos(phi) * math.cos(lam)))
    return (k * math.cos(phi) * math.sin(lam),
            -k * (math.cos(LAT0) * math.sin(phi) - math.sin(LAT0) * math.cos(phi) * math.cos(lam)))


def polygons(feature):
    g = feature["geometry"]
    return g["coordinates"] if g["type"] == "MultiPolygon" else [g["coordinates"]]


def inside(ring):
    """Whether the ring's middle is in the window."""
    lon = sum(p[0] for p in ring) / len(ring)
    lat = sum(p[1] for p in ring) / len(ring)
    return WINDOW[0] <= lon <= WINDOW[2] and WINDOW[1] <= lat <= WINDOW[3]


def area(ring):
    return abs(sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(ring, ring[1:] + ring[:1]))) / 2


def main():
    codes = sorted(os.path.basename(p)[:2].upper() for p in glob.glob(os.path.join(REPO, "countries", "*.yaml")))
    with open(sys.argv[1], encoding="utf-8") as fh:
        features = json.load(fh)["features"]
    ours, others = {}, []
    for f in features:
        code = f["properties"].get("ISO_A2_EH")
        rings = [poly[0] for poly in polygons(f)]
        if code in codes:
            ours[code] = [[project(*p[:2]) for p in r] for r in rings if inside(r)]
        else:
            # Neighbours, for the coastline: far ones fall outside the frame.
            others += [[project(*p[:2]) for p in r] for r in rings
                       if any(-60 <= p[0] <= 80 and 20 <= p[1] <= 85 for p in r)]
    missing = [c for c in codes if not ours.get(c)]
    if missing:
        sys.exit(f"no outline for {missing}")
    xs = [p[0] for rs in ours.values() for r in rs for p in r]
    ys = [p[1] for rs in ours.values() for r in rs for p in r]
    pad = 0.02 * (max(xs) - min(xs))
    x0, y0 = min(xs) - pad, min(ys) - pad
    scale = WIDTH / (max(xs) - min(xs) + 2 * pad)
    height = round((max(ys) - min(ys) + 2 * pad) * scale)

    def units(ring):
        # Points far outside the frame are pulled to its edge: nothing of them shows.
        out = []
        for x, y in ring:
            p = (min(max(round((x - x0) * scale * 2) / 2, -60), WIDTH + 60),
                 min(max(round((y - y0) * scale * 2) / 2, -60), height + 60))
            if not out or p != out[-1]:
                out.append(p)
        return out

    def path(rings):
        d = []
        for r in rings:
            r = units(r)
            if len(r) >= 3 and area(r) > 0.5:
                d.append("M" + "L".join(f"{x:g},{y:g}" for x, y in r) + "Z")
        return "".join(d)

    countries = {}
    for code, rings in ours.items():
        scaled = [units(r) for r in rings]
        big = max(scaled, key=area)
        entry = {"d": path(rings)}
        if sum(area(r) for r in scaled) < SMALL:
            entry["dot"] = [round(sum(p[0] for p in big) / len(big), 1), round(sum(p[1] for p in big) / len(big), 1)]
        countries[code] = entry
    frame = [r for r in others if any(-200 <= (x - x0) * scale <= WIDTH + 200 and -200 <= (y - y0) * scale <= height + 200 for x, y in r)]
    out = {"_doc": "Written by tools/europe_map.py from Natural Earth (public domain). Do not edit.",
           "width": WIDTH, "height": height, "countries": countries, "neighbours": path(frame)}
    with open(os.path.join(REPO, "tools", "europe_map.json"), "w", encoding="utf-8") as fh:
        json.dump(out, fh, separators=(",", ":"), ensure_ascii=False)
        fh.write("\n")
    print(f"{len(countries)} countries, {WIDTH} x {height}, dots: {sorted(c for c, e in countries.items() if 'dot' in e)}")


if __name__ == "__main__":
    main()
