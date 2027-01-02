<img src="docs/img/logo.png" alt="Kilowattlas logo" width="72" align="right">

# Kilowattlas contrib

[Kilowattlas](https://kilowattlas.com) is a live map of Europe's electricity:
every power plant, what each zone produces right now, and the price.

This repository is its open part: the facts about each country, and the code
that fetches public data. Add what you know about your country, and the map
names you where it shows that country.

## Status per country

[![Map of Europe, each country coloured by how much Kilowattlas has for it](docs/img/status.svg)](https://kilowattlas.github.io/kilowattlas-contrib/)

White countries have plants on the map and nothing else yet. Green ones have
all six steps.
**[Open the status page](https://kilowattlas.github.io/kilowattlas-contrib/)**
to see what each country has and the next thing it needs.

## The map

[![The Kilowattlas map of Europe](docs/img/map.png)](https://kilowattlas.com)

## Three ways to help

| Time | You need | Do this |
|---|---|---|
| 5 minutes | A link | [Suggest a data source](https://github.com/kilowattlas/kilowattlas-contrib/issues/new?template=data-source.yml). You know where your country publishes electricity data: tell us. |
| 30 minutes | A browser | Fill a gap in a country file: [step by step](#in-the-browser) below. Format: [docs/country-file.md](docs/country-file.md). |
| Longer | Go | Write a fetcher for a national source. [docs/fetchers.md](docs/fetchers.md). |

You need a free [GitHub account](https://github.com/signup) for all three.
Every pull request is checked automatically. Nothing to install, nothing to
sign.

### In the browser

A good first task is a country whose next step in [COVERAGE.md](COVERAGE.md)
is "Add the zone's EIC code and synchronous area": both are published by
ENTSO-E. A plant register or a real-time source is harder to find.

1. Open `countries/<code>.yaml` and press the pencil.
2. GitHub says you need to fork the repository. Press "Fork this
   repository": it makes your own copy, since only maintainers can write
   here.
3. Change the file and add your GitHub user name to `contributors`.
4. Press "Commit changes", then "Propose changes", then "Create pull
   request". Say in the pull request where you found each fact.

Leave COVERAGE.md alone: it is written again automatically after the merge.

## Let your AI agent do it

1. Fork this repository (the "Fork" button at the top) and open your fork in
   an AI coding agent: Claude Code, Cursor, Copilot, Codex or another. The
   fork is your own copy: only maintainers can write here, so a pull request
   comes from a copy.
2. Paste this:

   ```text
   Read AGENTS.md. Find the first available task in COVERAGE.md, as
   AGENTS.md says to pick it. Tell me in two sentences what you would add
   and where you would find it. Then wait for my go-ahead.
   ```

   Want your own country? Add "Take <country>." at the end.
3. Say go. The agent finds the source, changes the files, runs the checks and
   commits on a branch.
4. Open the pull request: push the branch, open your fork on GitHub and press
   "Compare & pull request".

After the pull request:

1. A bot reads it within minutes and comments. If you only filled in a
   country file (EIC code, synchronous area, a source, your name) and it
   finds each fact in the source you gave, it merges at once.
2. Anything else a maintainer reads, usually within a few days, and merges
   it or asks a question in the pull request.
3. After the next release, kilowattlas.com names you where it shows the
   country, and the status page shows the new level.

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
   request. Best is the publisher's own page: ENTSO-E, the grid operator,
   the regulator or the statistics office. Not Wikipedia, not a news
   article.
2. Never guess a licence. Unknown is `null`.
3. One pull request per country or per source.

## What is here

| Path | What |
|---|---|
| `countries/<code>.yaml` | One file per country: bidding zones, sources, licences, contributors |
| `sources/` | Go fetchers, standard library only |
| [data/municipal_capacity/](data/municipal_capacity/README.md) | Installed solar capacity per municipality, one CSV per country, renewed weekly. Each publisher's own licence |
| [COVERAGE.md](COVERAGE.md) | What each country has. Generated |
| [Status page](https://kilowattlas.github.io/kilowattlas-contrib/) | The same per country, as a map and a table with each country's next step |
| `tools/build.py` | Checks the country files, writes COVERAGE.md and the status page |
| `tools/review.py` | The bot's review: what it merges by itself, and why not |

## Credit

Add your GitHub user name to `contributors` in the country file you change.
After the next release, kilowattlas.com names you with a link to your
profile where it shows that country: in the map's panel and on the country's
page.

## Licence

Apache 2.0 ([LICENSE](LICENSE), [NOTICE](NOTICE)). A contribution is under
the same licence. The figures in `data/` are their publishers' and keep
the publishers' terms. Contributors get Kilowattlas's paid service free when
there is one.
