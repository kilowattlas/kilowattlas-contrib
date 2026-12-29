# Kilowattlas contrib

[Kilowattlas](https://kilowattlas.com) is a live map of Europe's electricity:
every power plant, what each zone produces right now, and the price.

This repository is its open part: the facts about each country, and the code
that fetches public data. Add what you know about your country, and the map
names you where it shows that country.

## Status per country

[![Map of Europe, each country coloured by how much Kilowattlas has for it](https://kilowattlas.github.io/kilowattlas-contrib/status.svg)](https://kilowattlas.github.io/kilowattlas-contrib/)

Red countries have plants on the map and nothing else yet. Green ones have
all five steps.
**[Open the status page](https://kilowattlas.github.io/kilowattlas-contrib/)**
to see what each country has and the next thing it needs.

## The map

[![The Kilowattlas map of Europe](docs/img/map.png)](https://kilowattlas.com)

## Three ways to help

| Time | You need | Do this |
|---|---|---|
| 5 minutes | A link | [Suggest a data source](https://github.com/kilowattlas/kilowattlas-contrib/issues/new?template=data-source.yml). You know where your country publishes electricity data: tell us. |
| 30 minutes | A browser | Fill a gap in a country file. Open `countries/<code>.yaml`, press the pencil, change it, press "Commit changes". GitHub makes the pull request. Format: [docs/country-file.md](docs/country-file.md). |
| Longer | Go | Write a fetcher for a national source. [docs/fetchers.md](docs/fetchers.md). |

Every pull request is checked automatically. Nothing to install, nothing to
sign.

## Most wanted

- A national source of production in real time, with a licence that allows
  showing it again.
- The national register of power plants.
- Installed solar capacity per municipality
  ([docs/municipal-capacity.md](docs/municipal-capacity.md)).
- EIC code and synchronous area of a bidding zone that lacks them.
- A `null` under `sources` in a country file filled in: name, URL, licence.
- A fix when a source changes its format. Corrections.

## Rules

1. Every fact needs a published source. Put the URL in the file or the pull
   request.
2. Never guess a licence. Unknown is `null`.
3. One pull request per country or per source.

## What is here

| Path | What |
|---|---|
| `countries/<code>.yaml` | One file per country: bidding zones, sources, licences, contributors |
| `sources/` | Go fetchers, standard library only |
| [COVERAGE.md](COVERAGE.md) | What each country has. Generated |
| [Status page](https://kilowattlas.github.io/kilowattlas-contrib/) | The same per country, as a map and a table with each country's next step |
| `tools/build.py` | Checks the country files, writes COVERAGE.md and the status page |

## Credit

Add your GitHub user name to `contributors` in the country file you change.
After the next release, kilowattlas.com names you with a link to your
profile where it shows that country: in the map's panel and on the country's
page.

## Licence

Apache 2.0 ([LICENSE](LICENSE), [NOTICE](NOTICE)). A contribution is under
the same licence. Contributors get Kilowattlas's paid service free when
there is one.
