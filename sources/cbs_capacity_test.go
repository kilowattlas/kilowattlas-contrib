package sources

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The table's periods as answered on 2026-12-29, cut down.
const cbsPeriodsAnswer = `{"odata.metadata":"x","value":[
	{"Key":"2024JJ00","Title":"2024","Description":null,"Status":"Definitief"},
	{"Key":"2025JJ00","Title":"2025","Description":null,"Status":"NaderVoorlopig"},
	{"Key":"2026JJ00","Title":"2026 t/m Q2","Description":null,"Status":"Voorlopig"}]}`

// Rows of a real answer (2026-12-29), cut down: the country, a province, the
// installations of unknown place, two municipalities and one without figures.
const cbsCapacityAnswer = `{"odata.metadata":"x","value":[
	{"RegioS":"NL01  ","Installaties_1":3368694,"OpgesteldVermogenOmvormers_3":26255317},
	{"RegioS":"PV20  ","Installaties_1":150000,"OpgesteldVermogenOmvormers_3":1900000},
	{"RegioS":"GM0000","Installaties_1":12,"OpgesteldVermogenOmvormers_3":90},
	{"RegioS":"GM0014","Installaties_1":46428,"OpgesteldVermogenOmvormers_3":351313},
	{"RegioS":"GM0599","Installaties_1":41942,"OpgesteldVermogenOmvormers_3":312424},
	{"RegioS":"GM0003","Installaties_1":null,"OpgesteldVermogenOmvormers_3":null}]}`

func TestParseCBSNewestPeriod(t *testing.T) {
	key, asOf, err := ParseCBSNewestPeriod([]byte(cbsPeriodsAnswer))
	if err != nil {
		t.Fatal(err)
	}
	if key != "2026JJ00" || !asOf.Equal(time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %s as of %s, want 2026JJ00 as of 2026-06-30", key, asOf)
	}
	// A whole year is for its last day, and the fourth quarter ends there too.
	for body, want := range map[string]time.Time{
		`{"value":[{"Key":"2025JJ00","Title":"2025"},{"Key":"2024JJ00","Title":"2024 "}]}`: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		`{"value":[{"Key":"2026JJ00","Title":"2026 t/m Q4"}]}`:                             time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		`{"value":[{"Key":"2026JJ00","Title":"2026 t/m Q1"}]}`:                             time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC),
	} {
		if _, asOf, err := ParseCBSNewestPeriod([]byte(body)); err != nil || !asOf.Equal(want) {
			t.Errorf("%s: got %s, %v, want %s", body, asOf, err, want)
		}
	}
	if _, _, err := ParseCBSNewestPeriod([]byte(`{"value":[{"Key":"2026KW02","Title":"2026 Q2"}]}`)); err == nil {
		t.Error("a list without a yearly period must be an error")
	}
}

func TestParseCBSCapacity(t *testing.T) {
	day := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	got, err := ParseCBSCapacity([]byte(cbsCapacityAnswer), day)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]MunicipalCapacity{
		"0014": {Country: "NL", Municipality: "0014", Kind: "solar", MW: 351.313, Units: 46428, AsOf: day},
		"0599": {Country: "NL", Municipality: "0599", Kind: "solar", MW: 312.424, Units: 41942, AsOf: day},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		if c != want[c.Municipality] {
			t.Errorf("%s: got %+v, want %+v", c.Municipality, c, want[c.Municipality])
		}
	}
	if _, err := ParseCBSCapacity([]byte(`<html>`), day); err == nil {
		t.Error("an answer that is not JSON must be an error")
	}
}

// Two requests: the periods, then every region of the newest, all sectors together.
func TestCBSCapacityFetch(t *testing.T) {
	var filter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Perioden"):
			w.Write([]byte(cbsPeriodsAnswer))
		case strings.HasSuffix(r.URL.Path, "/TypedDataSet"):
			filter = r.URL.Query().Get("$filter")
			w.Write([]byte(cbsCapacityAnswer))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewCBSCapacityClient()
	c.baseURL = srv.URL
	got, err := c.Fetch()
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := "SectorEnVermogensklasse eq 'E007161' and Perioden eq '2026JJ00'"; filter != want {
		t.Errorf("filter = %q, want %q", filter, want)
	}
	if !got[0].AsOf.Equal(time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("as of %s", got[0].AsOf)
	}
}

func TestCBSCapacityFetchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := NewCBSCapacityClient()
	c.baseURL = srv.URL
	if _, err := c.Fetch(); err == nil {
		t.Error("HTTP 503 must be an error")
	}
}
