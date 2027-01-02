package sources

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMunicipalCapacityCSV(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	text, n := MunicipalCapacityCSV("DK", []MunicipalCapacity{
		{Country: "DK", Municipality: "751", Kind: "solar", MW: 98.12345, Units: 4100, AsOf: day},
		{Country: "DK", Municipality: "101", Kind: "solar", MW: 61, AsOf: day},
		{Country: "SE", Municipality: "0180", Kind: "solar", MW: 1, AsOf: day},
		{Country: "DK", Municipality: "", Kind: "solar", MW: 1, AsOf: day},
		{Country: "DK", Municipality: "147", Kind: "solar", MW: -1, AsOf: day},
		{Country: "DK", Municipality: "153", Kind: "solar", MW: 1},
	})
	want := "country,municipality,kind,mw,units,as_of\nDK,101,solar,61.000,,2026-11-01\nDK,751,solar,98.123,4100,2026-11-01\n"
	if string(text) != want || n != 2 {
		t.Errorf("got %d rows:\n%s", n, text)
	}
}

// A country is written when its answer differs, left alone when the fetch
// fails or the answer is much shorter than the file, and a new country gets
// its file with no more than its fetcher.
func TestSnapshotMunicipalCapacity(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rows := func(country string, n int) []MunicipalCapacity {
		var out []MunicipalCapacity
		for i := 0; i < n; i++ {
			out = append(out, MunicipalCapacity{Country: country, Municipality: string(rune('a' + i)), Kind: "solar", MW: float64(i + 1), AsOf: day})
		}
		return out
	}
	answer := map[string][]MunicipalCapacity{"AA": rows("AA", 6), "BB": rows("BB", 3)}
	var fail error
	fetchers := map[string]MunicipalCapacityFetcher{}
	for _, code := range []string{"AA", "BB"} {
		fetchers[code] = MunicipalCapacityFetcher{Name: "test", Fetch: func() ([]MunicipalCapacity, error) {
			if code == "BB" && fail != nil {
				return nil, fail
			}
			return answer[code], nil
		}}
	}
	read := func(code string) string {
		text, _ := os.ReadFile(filepath.Join(dir, code+".csv"))
		return string(text)
	}

	got := SnapshotMunicipalCapacity(dir, fetchers, nil)
	if len(got) != 2 || !got[0].Changed || !got[1].Changed || got[0].Rows != 6 || got[0].Err != nil {
		t.Fatalf("first run: %+v", got)
	}
	if strings.Count(read("aa"), "\n") != 7 || strings.Count(read("bb"), "\n") != 4 {
		t.Fatalf("files: %q %q", read("aa"), read("bb"))
	}

	// The same answers again: nothing is written.
	for _, r := range SnapshotMunicipalCapacity(dir, fetchers, nil) {
		if r.Changed || r.Err != nil {
			t.Errorf("second run: %+v", r)
		}
	}

	// One fetch fails and the other answer has lost most of its rows: both files stay.
	fail = errors.New("HTTP 503")
	answer["AA"] = rows("AA", 2)
	before := read("aa") + read("bb")
	for _, r := range SnapshotMunicipalCapacity(dir, fetchers, nil) {
		if r.Changed || r.Err == nil {
			t.Errorf("bad day: %+v", r)
		}
	}
	if read("aa")+read("bb") != before {
		t.Error("a bad answer changed a file")
	}

	// A municipality more, and a country more: both are filled in.
	fail = nil
	answer["AA"] = rows("AA", 7)
	fetchers["CC"] = MunicipalCapacityFetcher{Name: "test", Fetch: func() ([]MunicipalCapacity, error) { return rows("CC", 1), nil }}
	got = SnapshotMunicipalCapacity(dir, fetchers, nil)
	if len(got) != 3 || !got[0].Changed || got[1].Changed || !got[2].Changed {
		t.Errorf("more: %+v", got)
	}
	if strings.Count(read("aa"), "\n") != 8 || read("cc") != "country,municipality,kind,mw,units,as_of\nCC,a,solar,1.000,,2026-11-01\n" {
		t.Errorf("files: %q %q", read("aa"), read("cc"))
	}

	// Only the countries asked for; one without a fetcher is an error.
	got = SnapshotMunicipalCapacity(dir, fetchers, []string{"CC", "ZZ"})
	if len(got) != 2 || got[0].Err != nil || got[1].Err == nil {
		t.Errorf("only: %+v", got)
	}
}

// A file is read back as it was written, over HTTP; a country without a file
// is told apart from a server that fails.
func TestMunicipalSnapshotClient(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	written := []MunicipalCapacity{
		{Country: "DK", Municipality: "101", Kind: "solar", MW: 61, AsOf: day},
		{Country: "DK", Municipality: "751", Kind: "solar", MW: 98.123, Units: 4100, AsOf: day},
	}
	text, _ := MunicipalCapacityCSV("DK", written)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data/dk.csv":
			w.Write(text)
		case "/data/se.csv": // another country's rows under the name
			w.Write(text)
		case "/data/no.csv":
			w.Write([]byte("country,municipality,kind,mw,units,as_of\nNO,0301,solar,many,,2026-11-01\n"))
		case "/data/fi.csv":
			http.Error(w, "down", http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewMunicipalSnapshotClient()
	c.BaseURL = srv.URL + "/data/"
	got, err := c.Fetch("DK")
	if err != nil || len(got) != 2 || got[0] != written[0] || got[1] != written[1] {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := c.Fetch("PL"); !errors.Is(err, ErrNoMunicipalSnapshot) {
		t.Errorf("a country without a file: %v", err)
	}
	for _, code := range []string{"SE", "NO", "FI"} {
		if _, err := c.Fetch(code); err == nil || errors.Is(err, ErrNoMunicipalSnapshot) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if _, err := ParseMunicipalCapacityCSV([]byte("municipality,mw\n101,61\n")); err == nil {
		t.Error("a file with other columns must be an error")
	}
}

// The committed files are read whole: what the workflow writes, a reader gets.
func TestTheCommittedSnapshotIsReadable(t *testing.T) {
	files, _ := filepath.Glob("../data/municipal_capacity/*.csv")
	if len(files) == 0 {
		t.Skip("no snapshot files")
	}
	for _, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := ParseMunicipalCapacityCSV(body)
		if err != nil || len(rows) == 0 {
			t.Errorf("%s: %d rows, %v", path, len(rows), err)
			continue
		}
		if want := strings.ToUpper(strings.TrimSuffix(filepath.Base(path), ".csv")); rows[0].Country != want {
			t.Errorf("%s has rows of %s", path, rows[0].Country)
		}
	}
}
