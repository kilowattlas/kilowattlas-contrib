package sources

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Rows of a real answer (2026-12-29), cut down: the row without a commune
// first, Ajaccio in Corsica, three arrondissements of Marseille, two of
// Paris, one of Lyon, and Fort-de-France overseas.
const odreCapacityAnswer = "\xef\xbb\xbfcodeinseecommune;kw;nb\r\n" +
	";365896.039;63123\r\n" +
	"2A004;5924.41;305\r\n" +
	"13201;1000.5;10\r\n" +
	"13202;2000;20\r\n" +
	"13216;499.5;5\r\n" +
	"75101;36;1\r\n" +
	"75120;64;3\r\n" +
	"69381;250;2\r\n" +
	"97209;8000;120\r\n"

const odreAbout = `{"dataset_id":"registre-national-installation-production-stockage-electricite-agrege","metas":{"default":{"title":"Registre national des installations de production et de stockage d'électricité (au 31/10/2026)","license":"Licence Ouverte v2.0 (Etalab)","modified":"2026-10-13T19:24:24+00:00"}}}`

func TestParseODRECapacity(t *testing.T) {
	day := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	got, err := ParseODRECapacity([]byte(odreCapacityAnswer), day)
	if err != nil {
		t.Fatal(err)
	}
	want := []MunicipalCapacity{
		{Country: "FR", Municipality: "13055", Kind: "solar", MW: 3.5, Units: 35, AsOf: day},
		{Country: "FR", Municipality: "2A004", Kind: "solar", MW: 5.92441, Units: 305, AsOf: day},
		{Country: "FR", Municipality: "69123", Kind: "solar", MW: 0.25, Units: 2, AsOf: day},
		{Country: "FR", Municipality: "75056", Kind: "solar", MW: 0.1, Units: 4, AsOf: day},
		{Country: "FR", Municipality: "97209", Kind: "solar", MW: 8, Units: 120, AsOf: day},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, c := range got {
		if c.Municipality != want[i].Municipality || c.Units != want[i].Units || c.MW < want[i].MW-1e-9 || c.MW > want[i].MW+1e-9 || !c.AsOf.Equal(day) || c.Country != "FR" || c.Kind != "solar" {
			t.Errorf("got %+v, want %+v", c, want[i])
		}
	}
	if _, err := ParseODRECapacity([]byte(`{"error_code":"ODSQLError"}`), day); err == nil {
		t.Error("an answer without the columns must be an error")
	}
}

func TestParseODREAsOf(t *testing.T) {
	got, err := ParseODREAsOf([]byte(odreAbout))
	if err != nil || !got.Equal(time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %s, %v", got, err)
	}
	if _, err := ParseODREAsOf([]byte(`{"metas":{"default":{"title":"Registre national"}}}`)); err == nil {
		t.Error("a title without a day must be an error")
	}
}

// Two requests: the dataset's description, then the sums per commune of solar.
func TestODRECapacityFetch(t *testing.T) {
	var where, group string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/exports/csv") {
			where, group = r.URL.Query().Get("where"), r.URL.Query().Get("group_by")
			w.Write([]byte(odreCapacityAnswer))
			return
		}
		w.Write([]byte(odreAbout))
	}))
	defer srv.Close()
	c := NewODRECapacityClient()
	c.baseURL = srv.URL
	got, err := c.Fetch()
	if err != nil || len(got) != 5 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if where != "filiere='Solaire'" || group != "codeinseecommune" {
		t.Errorf("where = %q, group_by = %q", where, group)
	}
}

func TestODRECapacityFetchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := NewODRECapacityClient()
	c.baseURL = srv.URL
	if _, err := c.Fetch(); err == nil {
		t.Error("HTTP 503 must be an error")
	}
}
