package sources

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Rows of a real file (2026-12-28), cut down, with a made-up commune without solar.
const lenedaCapacityAnswer = `"LAU1","Canton","LAU2","Commune","Biogaz Producteur [#]","Biogaz Performance [kW]","Biomasse Producteur [#]","Biomasse Performance [kW]","Cogénération Producteur [#]","Cogénération Performance [kW]","Eolienne Producteur [#]","Eolienne Performance [kW]","Installation hydroélectrique Producteur [#]","Installation hydroélectrique Performance [kW]","Installation photovoltaïque Producteur [#]","Installation photovoltaïque Performance [kW]"
"0005","Clervaux","0503","Parc Hosingen","1","1420.0","0","0.0","0","0.0","4","17350.0","0","0.0","581","14339.03"
"0001","Capellen","0104","Käerjeng","0","0.0","0","0.0","3","610.8","0","0.0","0","0.0","867","22033.58"
"0009","Nowhere","0999","Made-up","0","0.0","0","0.0","0","0.0","2","6000.0","0","0.0","0","0.0"
`

// The portal's description of the dataset (2026-12-29), cut down.
const lenedaAbout = `{"title":"La production d'énergie électrique au Luxembourg","license":"cc-zero","resources":[
	{"title":"open-data-power-generation-q1-2026.csv","url":"https://download.data.public.lu/resources/x/20260408-051231/open-data-power-generation-q1-2026.csv"},
	{"title":"open-data-power-generation-weekly-2026-12-21-commune.csv","url":"https://download.data.public.lu/resources/x/20261221-020013/open-data-power-generation-weekly-2026-12-21-commune.csv"},
	{"title":"open-data-power-generation-weekly-2026-12-28-not-grouped.csv","url":"https://download.data.public.lu/resources/x/20261228-020012/open-data-power-generation-weekly-2026-12-28-not-grouped.csv"},
	{"title":"open-data-power-generation-weekly-2026-12-28-commune.csv","url":"https://download.data.public.lu/resources/x/20261228-020013/open-data-power-generation-weekly-2026-12-28-commune.csv"},
	{"title":"open-data-power-generation-weekly-2026-12-28-canton.csv","url":"https://download.data.public.lu/resources/x/20261228-020014/open-data-power-generation-weekly-2026-12-28-canton.csv"}]}`

func TestParseLenedaCapacity(t *testing.T) {
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	got, err := ParseLenedaCapacity([]byte(lenedaCapacityAnswer), day)
	if err != nil {
		t.Fatal(err)
	}
	want := []MunicipalCapacity{
		{Country: "LU", Municipality: "0104", Kind: "solar", MW: 22.03358, Units: 867, AsOf: day},
		{Country: "LU", Municipality: "0503", Kind: "solar", MW: 14.33903, Units: 581, AsOf: day},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, c := range got {
		if c.Municipality != want[i].Municipality || c.Units != want[i].Units || c.MW < want[i].MW-1e-9 || c.MW > want[i].MW+1e-9 || !c.AsOf.Equal(day) || c.Country != "LU" || c.Kind != "solar" {
			t.Errorf("got %+v, want %+v", c, want[i])
		}
	}
	if _, err := ParseLenedaCapacity([]byte("LAU1,Canton\n1,Capellen\n"), day); err == nil {
		t.Error("a file without the columns must be an error")
	}
}

func TestParseLenedaNewestFile(t *testing.T) {
	link, asOf, err := ParseLenedaNewestFile([]byte(lenedaAbout))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(link, "/20261228-020013/open-data-power-generation-weekly-2026-12-28-commune.csv") {
		t.Errorf("link = %s", link)
	}
	if !asOf.Equal(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("as of %s", asOf)
	}
	if _, _, err := ParseLenedaNewestFile([]byte(`{"resources":[{"title":"open-data-power-generation-q1-2026.csv","url":"https://x"}]}`)); err == nil {
		t.Error("a dataset without a weekly file per commune must be an error")
	}
}

// Two requests: the dataset's files, then the newest file per commune.
func TestLenedaCapacityFetch(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "-commune.csv") {
			w.Write([]byte(lenedaCapacityAnswer))
			return
		}
		w.Write([]byte(strings.ReplaceAll(lenedaAbout, "https://download.data.public.lu", srv.URL)))
	}))
	defer srv.Close()
	c := NewLenedaCapacityClient()
	c.datasetURL = srv.URL
	got, err := c.Fetch()
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	})
	if _, err := c.Fetch(); err == nil {
		t.Error("HTTP 503 must be an error")
	}
}
