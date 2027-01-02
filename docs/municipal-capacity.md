# Capacity per municipality

Most solar panels are on roofs, and no open register lists them one by one.
Many countries publish the total per municipality instead. With it the map
can show solar where it stands.

Wanted per country: installed solar capacity in MW for every municipality,
from an official publisher, updated at least once a year.

To add a country:

1. Find the dataset and its licence. The licence must allow showing the
   figures again and publishing them in this repository, also commercially, with credit at most (CC0, CC BY, a
   national open-government licence). Not share-alike, not non-commercial.
   Unsure? Open an issue with the link.
2. Write `sources/<publisher>_capacity.go` in the shape of
   `energinet_capacity.go` (a plain JSON API) or
   `energimyndigheten_capacity.go` (a PxWeb statistics database, which many
   statistics offices run). It returns one `MunicipalCapacity` per
   municipality, for the newest period published:
   - `Municipality`: the country's official municipality code, as text. It
     must be the code on the municipality's boundary in OpenStreetMap,
     which is how the map finds the area: the `ref` tag, or the country's
     own tag where it has one (`ref:gemeentecode` in the Netherlands,
     `de:amtlicher_gemeindeschluessel` in Germany, `ref:INS` in Belgium,
     `ref:INSEE` in France, `ref:lau2` in Luxembourg,
     `swisstopo:BFS_NUMMER` in Switzerland, `teryt:terc` in Poland). Say in the pull request
     which tag it is and how many codes you matched.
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
5. Follow the [fetcher rules](fetchers.md), and run the checks in
   [country-file.md](country-file.md) as well.

A dataset that is a file to download (CSV, Excel) and has no API works the
same way: the fetcher downloads and reads the file. So does a register of
single installations with no table per municipality: the fetcher sums it
(`mastr_capacity.go` reads Germany's register out of its daily archive).

A source for a part of a country is welcome when the rest has none
(`fluvius_capacity.go`: the Flemish Region of Belgium). Say so in the
source's name in the country file. The same goes for a source that
leaves out a part of the installations (`ure_capacity.go`: Poland
without its micro-installations). A source that names municipalities
without their codes needs the codes by name in the fetcher's file. If it cannot be read with
Go's standard library, open an issue.

## The figures

Every country's newest figures are in this repository:
[data/municipal_capacity/](../data/municipal_capacity/README.md), one CSV
per country, with the table of publishers and licences. A workflow asks
every fetcher in `MunicipalCapacityFetchers` once a week and commits what
changed, so a new country's file comes by itself at the first run after its
fetcher is merged. To write the files yourself:

    cd sources && go run ./cmd/municipal-snapshot && cd .. && python tools/build.py

A file is left as it was when its publisher does not answer or answers with
fewer than half the rows.

A program that wants the figures reads the files and leaves the publishers
alone: `NewMunicipalSnapshotClient().Fetch("DK")` in `sources/`, or the
CSV itself from
`https://raw.githubusercontent.com/kilowattlas/kilowattlas-contrib/main/data/municipal_capacity/dk.csv`.
