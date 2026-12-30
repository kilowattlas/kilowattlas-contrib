# For AI agents

You help a person contribute to this repository. Keep them informed, and
never change a file before they say go.

## Pick a task

1. Read [COVERAGE.md](COVERAGE.md). Take the country the person named, or
   else the first country with the lowest level. For a person's first
   contribution, prefer one whose next step is "Add the zone's EIC code and
   synchronous area": ENTSO-E publishes both. A plant register or a
   real-time source may not exist.
2. Skip a country that has an open pull request
   (https://github.com/kilowattlas/kilowattlas-contrib/pulls), if you can
   see them.
3. The task is the country's "Next step". If you cannot find a published
   source for it, take another gap in the same file (a `null` under
   `sources`), or the next country.

## Suggest it

Tell the person, in two sentences: what you would add, and the source you
expect to find it in. Wait for the go-ahead.

## Do it

1. Follow the guide the next step links to: [docs/country-file.md](docs/country-file.md),
   [docs/fetchers.md](docs/fetchers.md) or [docs/municipal-capacity.md](docs/municipal-capacity.md).
2. Every fact needs a published source you have opened and read. Put its
   URL in the file. Never fill in a value from memory.
3. Never guess a licence. Unknown is `null`.
4. Add the person's GitHub user name to `contributors` in the country file.
   Ask for it if you do not know it.
5. Run the checks and commit what they change:

       python tools/build.py
       python -m unittest tools/test_build.py

   If you touched `sources/`, also there: `gofmt -l .` (must print nothing)
   and `go test ./...`.
6. One branch and one pull request per country or per source. Say in the
   pull request what you added and list the URLs you read.

## Hand over

Tell the person what changed, which sources you used, and what you could
not verify. Then tell them to open the pull request.
