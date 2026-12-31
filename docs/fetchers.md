# Fetchers

A fetcher is a Go file in `sources/` that asks one public source and parses
the answer.

| File | Source | Gives | Key |
|---|---|---|---|
| `entsoe*.go` | ENTSO-E Transparency Platform | Prices, generation, load, flows, capacities, imbalance prices | Yes |
| `esett.go` | eSett Open Data | Nordic production per zone and kind | No |
| `fingrid.go` | Fingrid open data | Finland in real time | Yes |
| `energinet.go` | Energinet, Energi Data Service | Denmark in real time | No |
| `energinet_fuels.go` | Energinet, Energi Data Service | Denmark's thermal generation per fuel, by the hour | No |
| `energinet_capacity.go` | Energinet, Energi Data Service | Denmark's solar capacity per municipality | No |
| `energimyndigheten_capacity.go` | Energimyndigheten, statistics database | Sweden's solar capacity per municipality | No |
| `elhub_capacity.go` | Elhub, Energy Data API | Norway's solar capacity per municipality | No |
| `cbs_capacity.go` | Statistics Netherlands (CBS), StatLine | The Netherlands' solar capacity per municipality | No |
| `energiereporter_capacity.go` | Energie Reporter (geoimpact, EnergieSchweiz) | Switzerland's solar capacity per municipality | No |
| `fluvius_capacity.go` | Fluvius Open Data | Flanders' solar capacity per municipality | No |
| `leneda_capacity.go` | Leneda (Creos), data.public.lu | Luxembourg's solar capacity per commune | No |
| `mastr_capacity.go` | Bundesnetzagentur, Marktstammdatenregister | Germany's solar capacity per municipality | No |
| `odre_capacity.go` | Open Data Réseaux Énergies, national register | France's solar capacity per commune | No |
| `ure_capacity.go` | Urząd Regulacji Energetyki (URE), Mapa OZE | Poland's solar capacity per gmina, without micro-installations | No |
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
