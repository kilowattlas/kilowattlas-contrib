package sources

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Rows of a real answer (2026-12-29), cut down: Aartselaar, Deinze under its
// two grid operators, the row without a municipality, Tubize in Wallonia
// ("Tubeke"), and a wind row.
const fluviusCapacityAnswer = `[
	{"peildatum":"2026-11","dnb":"FLUVIUS ANTWERPEN","hoofdgemeente":"AARTSELAAR","technologie":"ZONNE-ENERGIE","aantalinstallaties":2341,"geinstalleerdvermogen_kva":15754.47},
	{"peildatum":"2026-11","dnb":"IMEWO","hoofdgemeente":"DEINZE","technologie":"ZONNE-ENERGIE","aantalinstallaties":9000,"geinstalleerdvermogen_kva":60000.5},
	{"peildatum":"2026-11","dnb":"GASELWEST","hoofdgemeente":"DEINZE","technologie":"ZONNE-ENERGIE","aantalinstallaties":1000,"geinstalleerdvermogen_kva":9999.5},
	{"peildatum":"2026-11","dnb":"IVERLEK","hoofdgemeente":null,"technologie":"ZONNE-ENERGIE","aantalinstallaties":40,"geinstalleerdvermogen_kva":400.1},
	{"peildatum":"2026-11","dnb":"IVERLEK","hoofdgemeente":"TUBEKE","technologie":"ZONNE-ENERGIE","aantalinstallaties":3,"geinstalleerdvermogen_kva":20.0},
	{"peildatum":"2026-11","dnb":"FLUVIUS ANTWERPEN","hoofdgemeente":"AARTSELAAR","technologie":"WINDENERGIE","aantalinstallaties":1,"geinstalleerdvermogen_kva":2000.0}
]`

func TestParseFluviusCapacity(t *testing.T) {
	got, err := ParseFluviusCapacity([]byte(fluviusCapacityAnswer))
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	want := []MunicipalCapacity{
		{Country: "BE", Municipality: "11001", Kind: "solar", MW: 15.75447, Units: 2341, AsOf: day},
		{Country: "BE", Municipality: "44083", Kind: "solar", MW: 70, Units: 10000, AsOf: day},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, c := range got {
		if c.Municipality != want[i].Municipality || c.Units != want[i].Units || c.MW < want[i].MW-1e-9 || c.MW > want[i].MW+1e-9 || !c.AsOf.Equal(day) || c.Country != "BE" || c.Kind != "solar" {
			t.Errorf("got %+v, want %+v", c, want[i])
		}
	}
	if _, err := ParseFluviusCapacity([]byte(`<html>`)); err == nil {
		t.Error("an answer that is not JSON must be an error")
	}
	if got, err := ParseFluviusCapacity([]byte(`[]`)); err != nil || len(got) != 0 {
		t.Errorf("an empty answer: %+v, %v", got, err)
	}
}

// The Flemish Region has 285 municipalities, each with its own five-digit code.
func TestFlemishNIS(t *testing.T) {
	if len(flemishNIS) != 285 {
		t.Errorf("%d municipalities, want 285", len(flemishNIS))
	}
	seen := map[string]string{}
	for name, code := range flemishNIS {
		if len(code) != 5 {
			t.Errorf("%s: code %q", name, code)
		}
		if other, taken := seen[code]; taken {
			t.Errorf("%s and %s share the code %s", name, other, code)
		}
		seen[code] = name
	}
}

func TestFluviusCapacityFetch(t *testing.T) {
	var where string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		where = r.URL.Query().Get("where")
		w.Write([]byte(fluviusCapacityAnswer))
	}))
	defer srv.Close()
	c := NewFluviusCapacityClient()
	c.baseURL = srv.URL
	got, err := c.Fetch()
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if where != `technologie="ZONNE-ENERGIE"` {
		t.Errorf("where = %q", where)
	}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	})
	if _, err := c.Fetch(); err == nil {
		t.Error("HTTP 503 must be an error")
	}
}
