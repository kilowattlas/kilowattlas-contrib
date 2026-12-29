# Country file

One file per country: `countries/<code>.yaml`. Every key, with Norway as the example:

```yaml
code: "NO"                 # always quoted: bare NO is false in YAML
name: Norway
name_sv: Norge
time_zone: Europe/Oslo
view: [[4.0, 57.8], [31.5, 71.3]]   # [[west, south], [east, north]]

zones:
  - code: NO2
    eic: "10YNO-2--------T"
    sync_area: nordic      # nordic | continental
    city: Kristiansand     # optional
    counties: [...]        # optional; the zone without a list has the rest

realtime: null             # name of a fetcher in sources/ (energinet, fingrid)
municipal_capacity: energinet   # optional: name of the country's fetcher of capacity per municipality

sources:                   # one entry per part: zones, realtime, municipal_capacity, plant_register, plants
  zones:
    name: "who publishes it"
    url: https://...
    licence: "licence by name"   # null if unknown; never guess

plant_measurements:        # measured output of single plants; [] if none
  - source: "publisher and dataset"
    url: https://...
    covers: "which plants"
    licence: "licence or terms by name"
    reuse: free            # free | owner_consent
    consent: null          # owner_consent only: where the consent is on record

contributors: [your-github-name]   # optional; add yourself, no @
```

`files` and `unit_data` are set by the maintainers. Leave them as they are.

Rules:

1. Every fact needs a published source. Put the URL in the file or the pull
   request.
2. Every pull request is checked automatically. To run the same checks
   yourself (Python 3, PyYAML):

       python tools/build.py
       python -m unittest tools/test_build.py

   The first validates all files and rewrites COVERAGE.md and the map in
   docs/img/status.svg. Commit what it changed.
   If the check says a file is stale and you cannot run Python, say so
   in the pull request and a maintainer does it.
