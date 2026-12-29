# Kilowattlas contrib

The open part of [Kilowattlas](https://kilowattlas.com), the live map of
electricity.

- `countries/<code>.yaml`: facts about each country (bidding zones, sources,
  licences). [COVERAGE.md](COVERAGE.md) is generated from them and shows
  what is missing.
- `sources/`: Go fetchers that ask a public source and parse the answer.

## Wanted

- EIC code and synchronous area of a zone that lacks them.
- A `null` under `sources` in a country file filled in: name, URL, licence.
- A national source of real-time output, or of measured output per plant,
  whose licence allows showing it again. With a fetcher if you can.
- Installed solar capacity per municipality for a country that lacks it
  (see [Capacity per municipality](#capacity-per-municipality)).
- A fix when a source changes its format.
- Corrections.

## Country file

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
2. After every change, run (Python 3, PyYAML):

       python tools/build.py
       python -m unittest tools/test_build.py

   The first validates all files and rewrites COVERAGE.md. Commit both.

## Fetcher

| File | Source | Gives | Key |
|---|---|---|---|
| `entsoe*.go` | ENTSO-E Transparency Platform | Prices, generation, load, flows, capacities, imbalance prices | Yes |
| `esett.go` | eSett Open Data | Nordic production per zone and kind | No |
| `fingrid.go` | Fingrid open data | Finland in real time | Yes |
| `energinet.go` | Energinet, Energi Data Service | Denmark in real time | No |
| `energinet_fuels.go` | Energinet, Energi Data Service | Denmark's thermal generation per fuel, by the hour | No |
| `energinet_capacity.go` | Energinet, Energi Data Service | Denmark's solar capacity per municipality | No |
| `energimyndigheten_capacity.go` | Energimyndigheten, statistics database | Sweden's solar capacity per municipality | No |
| `ecb.go` | European Central Bank | Euro reference rates | No |
| `openmeteo.go` | Open-Meteo | Wind forecast | No |

Use:

    go get github.com/kilowattlas/kilowattlas-contrib/sources

```go
client := sources.NewEnerginetClient()
points, err := client.Fetch(time.Now().Add(-time.Hour))
```

Rules:

1. Copy the shape of `energinet.go`: a client with `Fetch`, a `Parse…`
   function, a test.
2. Import the standard library only (`boundary_test.go` checks it). No
   storage, no scheduling.
3. First comment of the file: the source, its licence, its request limits.
4. The test parses a real answer saved in the test file. Tests never call
   the source.
5. In `sources/`, run `gofmt -l .` (must print nothing) and `go test ./...`.
6. A new real-time source: set it as the country's `realtime` in the same
   pull request.

## Capacity per municipality

Most solar panels are on roofs, and no open register lists them one by one.
Many countries publish the total per municipality instead. With it the map
can show solar where it stands.

Wanted per country: installed solar capacity in MW for every municipality,
from an official publisher, updated at least once a year.

To add a country:

1. Find the dataset and its licence. The licence must allow showing the
   figures again, also commercially, with credit at most (CC0, CC BY, a
   national open-government licence). Not share-alike, not non-commercial.
   Unsure? Open an issue with the link.
2. Write `sources/<publisher>_capacity.go` in the shape of
   `energinet_capacity.go` (a plain JSON API) or
   `energimyndigheten_capacity.go` (a PxWeb statistics database, which many
   statistics offices run). It returns one `MunicipalCapacity` per
   municipality, for the newest period published:
   - `Municipality`: the country's official municipality code, as text. It
     must be the `ref` tag of the municipality's boundary in OpenStreetMap,
     which is how the map finds the area. Say in the pull request how many
     codes you matched.
   - `Kind`: `"solar"`.
   - `MW`: as the publisher counts it. Say in the file's first comment
     whether it is panel (DC) or inverter (AC) capacity, if the publisher
     says.
   - `Units`: number of installations, 0 if not given.
   - `AsOf`: the day the figures are for.
   Leave out a row without a figure, also one the publisher withholds.
   Never write 0 for unknown.
3. Add the fetcher to `MunicipalCapacityFetchers` in
   `sources/municipal_capacity.go`, under the country's code.
4. In the country file, set `municipal_capacity` to the fetcher's name and
   add `sources.municipal_capacity` with name, URL and licence. All three
   are required. kilowattlas.com shows the name as the source of the
   figures, with a link to the URL.
5. Follow the fetcher rules above, and run both sets of checks.

A dataset that is a file to download (CSV, Excel) and has no API works the
same way: the fetcher downloads and reads the file. If it cannot be read with
Go's standard library, open an issue.

## Pull requests

One per country or per source. Unsure, or no time? Open an issue with what
you know.

## Credit

Add your GitHub user name to `contributors` in the country file you change.
After the next release, kilowattlas.com names you with a link to your
profile where it shows that country: in the map's panel and on the country's
page.

## Licence

Apache 2.0 ([LICENSE](LICENSE), [NOTICE](NOTICE)). Nothing to sign: a
contribution is under the same licence. Contributors get Kilowattlas's paid
service free when there is one.
