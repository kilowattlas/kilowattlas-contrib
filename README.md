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

sources:                   # one entry per part: zones, realtime, plant_register, plants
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

## Pull requests

One per country or per source. Unsure, or no time? Open an issue with what
you know.

## Credit

Add your GitHub user name to `contributors` in the country file you change.
After the next release, the country's page on kilowattlas.com names you with
a link to your profile. Only countries with production per zone have a page.

## Licence

Apache 2.0 ([LICENSE](LICENSE), [NOTICE](NOTICE)). Nothing to sign: a
contribution is under the same licence. Contributors get Kilowattlas's paid
service free when there is one.
