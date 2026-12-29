package sources

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Rows of the real file (2026-12-30), cut down to some of its columns, with
// a made-up municipality without a figure.
const energieReporterAnswer = `bfs_nr,municipality,canton,electric_car_share,solar_potential_usage,solar_power_installed_kwp,solar_potential_usage_last_change,renewable_heating_share
1,Aeugst am Albis,ZH,0.107656,0.108938,1771,2026-09-16,0.739286
2,Affoltern am Albis,ZH,0.062536,0.161745,11830,2026-11-13,0.562842
261,Zürich,ZH,0.05,0.07,120500.5,2026-11-12,0.4
9999,Made-up,ZH,0.05,,,2026-11-12,0.4
`

func TestParseEnergieReporterCapacity(t *testing.T) {
	got, err := ParseEnergieReporterCapacity([]byte(energieReporterAnswer))
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	want := map[string]float64{"1": 1.771, "2": 11.83, "261": 120.5005}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		mw, ok := want[c.Municipality]
		if !ok || c.MW < mw-1e-9 || c.MW > mw+1e-9 || !c.AsOf.Equal(day) || c.Country != "CH" || c.Kind != "solar" || c.Units != 0 {
			t.Errorf("got %+v", c)
		}
	}
	if _, err := ParseEnergieReporterCapacity([]byte("canton,solar\nZH,1\n")); err == nil {
		t.Error("a file without the columns must be an error")
	}
}

// One request: the archive, of which the municipalities' file is read.
func TestEnergieReporterCapacityFetch(t *testing.T) {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, text := range map[string]string{"README.txt": "Energie Reporter", energieReporterFile: energieReporterAnswer} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(text))
	}
	w.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive.Bytes())
	}))
	defer srv.Close()
	c := NewEnergieReporterCapacityClient()
	c.url = srv.URL
	got, err := c.Fetch()
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not an archive"))
	})
	if _, err := c.Fetch(); err == nil {
		t.Error("an answer that is no archive must be an error")
	}
}
