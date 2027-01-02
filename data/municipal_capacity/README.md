<!-- Written by tools/build.py. Do not edit. -->
# Capacity per municipality: the figures

Each country's newest installed capacity per municipality, as its publisher gives it, summed per municipality where the publisher lists single installations. Written once a week by the snapshot workflow (`sources/cmd/municipal-snapshot`); a file's history in git is the country's history.

**These files are not under this repository's Apache licence.** Each is its publisher's data, under the publisher's terms: credit the publisher named here, with the day of the figures, and say that the figures were summed per municipality.

| Country | File | Municipalities | MW | As of | Publisher | Licence |
|---|---|---:|---:|---|---|---|
| Belgium (BE) | [be.csv](be.csv) | 285 | 8045 | 2026-11-30 | [Fluvius Open Data: Lokale productie-installaties per gemeente (Flemish Region)](https://opendata.fluvius.be/explore/dataset/1_33-lp-open-data-fluvius/information/) | Open data license - FLUVIUS (attribution) |
| Switzerland (CH) | [ch.csv](ch.csv) | 2105 | 9004 | 2026-12-07 | [Energie Reporter (geoimpact, EnergieSchweiz), from the Federal Office of Energy's register of electricity production plants](https://www.energiereporter.ch) | CC BY 4.0 |
| Germany (DE) | [de.csv](de.csv) | 11002 | 121251 | 2027-01-02 | [Bundesnetzagentur: Marktstammdatenregister](https://www.marktstammdatenregister.de/MaStR/Datendownload) | dl-de/by-2-0 |
| Denmark (DK) | [dk.csv](dk.csv) | 98 | 5393 | 2026-12-01 | [Energinet, Energi Data Service: Capacity per Municipality](https://www.energidataservice.dk/tso-electricity/CapacityPerMunicipality) | CC BY 4.0 |
| France (FR) | [fr.csv](fr.csv) | 26980 | 36185 | 2026-10-31 | [Open Data Réseaux Énergies: Registre national des installations de production et de stockage d'électricité (RTE, Enedis, EDF SEI, ELD)](https://odre.opendatasoft.com/explore/dataset/registre-national-installation-production-stockage-electricite-agrege/information/) | Licence Ouverte v2.0 (Etalab) |
| Luxembourg (LU) | at the next run | | | | [Leneda (Creos): La production d'énergie électrique au Luxembourg](https://data.public.lu/fr/datasets/la-production-denergie-electrique-au-luxembourg/) | CC0 1.0 |
| Netherlands (NL) | [nl.csv](nl.csv) | 342 | 26105 | 2026-06-30 | [CBS StatLine: Zonnestroom; vermogen, bedrijven en woningen, regio (85005NED)](https://opendata.cbs.nl/statline/#/CBS/nl/dataset/85005NED/table) | CC BY 4.0 |
| Norway (NO) | [no.csv](no.csv) | 324 | 1033 | 2027-01-01 | [Elhub, Energy Data API: installed capacity per municipality](https://api.elhub.no/energy-data-api) | CC BY 4.0 |
| Poland (PL) | [pl.csv](pl.csv) | 1757 | 13397 | 2026-09-30 | [Urząd Regulacji Energetyki (URE): installations of renewable energy (Mapa OZE), without micro-installations](https://www.ure.gov.pl/pl/oze/potencjal-krajowy-oze/8108,Instalacje-odnawialnych-zrodel-energii.html) | URE's terms of re-use of public sector information (attribution, with the day of retrieval) |
| Sweden (SE) | [se.csv](se.csv) | 280 | 5328 | 2025-12-31 | [Energimyndigheten, Nätanslutna solcellsanläggningar (EN0123)](https://www.energimyndigheten.se/statistik/officiell-energistatistik/tillforsel-och-anvandning/natanslutna-solcellsanlaggningar/) | Energimyndigheten's terms of use for statistics (free re-use with the credit "Källa: Energimyndigheten") |

9 countries, 43173 municipalities, 225743 MW.

Columns: `country` (two letters), `municipality` (the country's official code, see [docs/municipal-capacity.md](../../docs/municipal-capacity.md)), `kind` (`solar`), `mw` (as the publisher counts it: panels or inverters, the fetcher's first comment says which), `units` (installations, empty if not published), `as_of` (the day the figures are for).

A country whose publisher leaves out a part says so in its publisher's name above.
