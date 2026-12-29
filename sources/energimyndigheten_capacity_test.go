package sources

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The table's variables as the database gives them (2026-12-29), cut down to
// two years, the country, a county and three municipalities. With the byte
// order mark PxWeb sends.
const energimyndighetenVariables = "\xef\xbb\xbf" + `{"title":"Nätanslutna solcellsanläggningar, antal och installerad effekt, från år 2016 -","variables":[
	{"code":"År","text":"År","values":["8","9"],"valueTexts":["2024","2025"],"time":true},
	{"code":"Region","text":"Region","values":["0","4","56","87","311"],"valueTexts":["00 Riket","05 Östergötlands län","0480 Nyköping","0580 Linköping","2584 Kiruna"]},
	{"code":"Effektklass","text":"Effektklass","values":["0","1","2","3"],"valueTexts":["< 20 kW","20 kW - 1 000 kW","> 1 000 kW","Totalt"]},
	{"code":"Kategori","text":"Kategori","values":["0","1"],"valueTexts":["Solcellsanläggningar, antal","Installerad effekt (MW)"]}]}`

// Cells of a real answer for the same regions: Nyköping's total is withheld.
const energimyndighetenCells = "\xef\xbb\xbf" + `{"columns":[{"code":"År","text":"År","type":"t"},{"code":"Region","text":"Region","type":"d"},
	{"code":"Effektklass","text":"Effektklass","type":"d"},{"code":"Kategori","text":"Kategori","type":"d"},
	{"code":"Nätanslutna solcellsanläggningar","text":"Nätanslutna solcellsanläggningar","type":"c"}],"comments":[],"data":[
	{"key":["9","0","3","0"],"values":["314579.00"]},{"key":["9","0","3","1"],"values":["5541.37"]},
	{"key":["9","4","3","0"],"values":["17000.00"]},{"key":["9","4","3","1"],"values":["300.00"]},
	{"key":["9","56","3","0"],"values":[".."]},{"key":["9","56","3","1"],"values":[".."]},
	{"key":["9","87","3","0"],"values":["4833.00"]},{"key":["9","87","3","1"],"values":["98.34"]},
	{"key":["9","87","2","1"],"values":["15.49"]},
	{"key":["8","87","3","0"],"values":["4500.00"]},{"key":["8","87","3","1"],"values":["90.00"]},
	{"key":["9","311","3","0"],"values":["107.00"]},{"key":["9","311","3","1"],"values":["1.25"]}],
	"metadata":[{"updated":"2026-04-07T07:00:00Z","source":"Energimyndigheten"}]}`

func TestParseEnergimyndighetenCapacity(t *testing.T) {
	got, err := ParseEnergimyndighetenCapacity([]byte(energimyndighetenVariables), []byte(energimyndighetenCells))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 { // Linköping and Kiruna of 2025
		t.Fatalf("got %d rows: %+v", len(got), got)
	}
	want := MunicipalCapacity{Country: "SE", Municipality: "0580", Kind: "solar", MW: 98.34, Units: 4833,
		AsOf: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}
	found := false
	for _, c := range got {
		if c == want {
			found = true
		}
		// The country, a county, and the municipality whose figure is withheld.
		if c.Municipality != "0580" && c.Municipality != "2584" {
			t.Errorf("%s must be left out", c.Municipality)
		}
	}
	if !found {
		t.Errorf("Linköping (0580) missing or wrong: %+v", got)
	}
}

// An answer that lacks one of the table's variables is an error, not zero
// municipalities: the table has changed and the fetcher must be looked at.
func TestParseEnergimyndighetenCapacityRefusesAnotherTable(t *testing.T) {
	cells := strings.Replace(energimyndighetenCells, `{"code":"Kategori","text":"Kategori","type":"d"},`, "", 1)
	if _, err := ParseEnergimyndighetenCapacity([]byte(energimyndighetenVariables), []byte(cells)); err == nil {
		t.Error("no error for an answer without the column Kategori")
	}
	if _, err := ParseEnergimyndighetenCapacity([]byte(`{"variables":[]}`), []byte(energimyndighetenCells)); err == nil {
		t.Error("no error for a table without variables")
	}
}

// Fetch asks for the variables, then for the newest year and the total of
// all sizes, by the value the table itself gives "Totalt".
func TestEnergimyndighetenCapacityFetch(t *testing.T) {
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Write([]byte(energimyndighetenVariables))
			return
		}
		body := make([]byte, 1024)
		n, _ := r.Body.Read(body)
		asked = string(body[:n])
		w.Write([]byte(energimyndighetenCells))
	}))
	defer server.Close()
	client := &EnergimyndighetenCapacityClient{baseURL: server.URL, client: server.Client()}
	got, err := client.Fetch()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, part := range []string{`"code":"År"`, `"filter":"top"`, `"code":"Effektklass"`, `"values":["3"]`} {
		if !strings.Contains(asked, part) {
			t.Errorf("the question lacks %s: %s", part, asked)
		}
	}
}
