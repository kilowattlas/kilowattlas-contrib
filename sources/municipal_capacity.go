package sources

import "time"

// Installed capacity per municipality, from a country's own public
// statistics. It is how the map knows of the many small installations (solar
// on roofs above all) that no open register lists one by one.
//
// One fetcher per country. To add a country: write a file like
// energinet_capacity.go, energimyndigheten_capacity.go or elhub_capacity.go, add it to MunicipalCapacityFetchers below, and name
// it as `municipal_capacity` in the country's file (docs/municipal-capacity.md says how).

// MunicipalCapacity is the capacity of one kind of source in one municipality.
type MunicipalCapacity struct {
	// Country is the two-letter code of the country file.
	Country string
	// Municipality is the country's official code of the municipality, as
	// the publisher writes it (Denmark: "101" for Copenhagen). It is the
	// code on the municipality's boundary in OpenStreetMap: its `ref`, or the
	// country's own tag where it has one (the Netherlands: ref:gemeentecode,
	// Germany: de:amtlicher_gemeindeschluessel, Belgium: ref:INS,
	// France: ref:INSEE, Luxembourg: ref:lau2,
	// Switzerland: swisstopo:BFS_NUMMER, Poland: teryt:terc).
	Municipality string
	// Kind is the kind of source: "solar".
	Kind string
	// MW is the installed capacity, as the publisher counts it.
	MW float64
	// Units is the number of installations, or 0 if the publisher gives none.
	Units int
	// AsOf is the day the figures are for (UTC midnight).
	AsOf time.Time
}

// MunicipalCapacityFetcher asks one publisher.
type MunicipalCapacityFetcher struct {
	// Name is the fetcher's name, the country file's `municipal_capacity`.
	Name string
	// Fetch gives the newest published figures, every municipality at once.
	// Ask at most once a day.
	Fetch func() ([]MunicipalCapacity, error)
}

// MunicipalCapacityFetchers are the countries that have one, by country code.
var MunicipalCapacityFetchers = map[string]MunicipalCapacityFetcher{
	"BE": {Name: "fluvius", Fetch: func() ([]MunicipalCapacity, error) { return NewFluviusCapacityClient().Fetch() }},
	"CH": {Name: "energiereporter", Fetch: func() ([]MunicipalCapacity, error) { return NewEnergieReporterCapacityClient().Fetch() }},
	"DE": {Name: "mastr", Fetch: func() ([]MunicipalCapacity, error) { return NewMaStRCapacityClient().Fetch() }},
	"DK": {Name: "energinet", Fetch: func() ([]MunicipalCapacity, error) { return NewEnerginetCapacityClient().Fetch() }},
	"FR": {Name: "odre", Fetch: func() ([]MunicipalCapacity, error) { return NewODRECapacityClient().Fetch() }},
	"LU": {Name: "leneda", Fetch: func() ([]MunicipalCapacity, error) { return NewLenedaCapacityClient().Fetch() }},
	"NL": {Name: "cbs", Fetch: func() ([]MunicipalCapacity, error) { return NewCBSCapacityClient().Fetch() }},
	"NO": {Name: "elhub", Fetch: func() ([]MunicipalCapacity, error) { return NewElhubCapacityClient().Fetch() }},
	"PL": {Name: "ure", Fetch: func() ([]MunicipalCapacity, error) { return NewURECapacityClient().Fetch() }},
	"SE": {Name: "energimyndigheten", Fetch: func() ([]MunicipalCapacity, error) { return NewEnergimyndighetenCapacityClient().Fetch() }},
}
