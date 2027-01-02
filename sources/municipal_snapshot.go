package sources

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The snapshot: every country's newest capacity per municipality as a file
// in this repository, data/municipal_capacity/<country>.csv, so that nobody
// has to ask the publishers to have the figures (Germany's are a download of
// more than a gigabyte). The snapshot workflow writes it once a week with
// cmd/municipal-snapshot; tools/build.py writes the table of the files, with
// each publisher and licence, beside them.
//
// It covers whatever MunicipalCapacityFetchers has: a new country's file
// comes with the first run after its fetcher is added, and a municipality
// that a publisher adds comes with the next run.

// municipalSnapshotHead is the first row of a snapshot file.
var municipalSnapshotHead = []string{"country", "municipality", "kind", "mw", "units", "as_of"}

// MunicipalCapacityCSV gives the rows of one country as the snapshot's CSV:
// sorted by municipality and kind, the capacity in MW with three decimals
// (a kilowatt), the number of installations empty where the publisher gives
// none, the day as YYYY-MM-DD. A row of another country, without a
// municipality, without a day or with a negative capacity is left out.
func MunicipalCapacityCSV(country string, rows []MunicipalCapacity) ([]byte, int) {
	kept := make([]MunicipalCapacity, 0, len(rows))
	for _, r := range rows {
		if r.Country != country || r.Municipality == "" || r.Kind == "" || r.MW < 0 || r.AsOf.IsZero() {
			continue
		}
		kept = append(kept, r)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].Municipality != kept[j].Municipality {
			return kept[i].Municipality < kept[j].Municipality
		}
		return kept[i].Kind < kept[j].Kind
	})
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	w.Write(municipalSnapshotHead)
	for _, r := range kept {
		units := ""
		if r.Units > 0 {
			units = strconv.Itoa(r.Units)
		}
		w.Write([]string{r.Country, r.Municipality, r.Kind, strconv.FormatFloat(r.MW, 'f', 3, 64), units, r.AsOf.Format("2006-01-02")})
	}
	w.Flush()
	return out.Bytes(), len(kept)
}

// SnapshotMunicipalCapacity asks the fetchers of the given countries (all of
// them if none is given) and writes each answer to dir/<country>.csv. It
// gives what it did per country, in the order of the codes.
//
// A country's file is left as it is when the fetch fails, when the answer is
// empty, and when the answer has fewer than half the rows of the file: a
// publisher's bad day must not empty the snapshot.
func SnapshotMunicipalCapacity(dir string, fetchers map[string]MunicipalCapacityFetcher, only []string) []MunicipalSnapshotResult {
	codes := only
	if len(codes) == 0 {
		for code := range fetchers {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	var out []MunicipalSnapshotResult
	for _, code := range codes {
		res := MunicipalSnapshotResult{Country: code}
		f, ok := fetchers[code]
		if !ok {
			res.Err = fmt.Errorf("no fetcher of capacity per municipality")
			out = append(out, res)
			continue
		}
		rows, err := f.Fetch()
		if err != nil {
			res.Err = err
			out = append(out, res)
			continue
		}
		text, n := MunicipalCapacityCSV(code, rows)
		res.Rows = n
		path := filepath.Join(dir, strings.ToLower(code)+".csv")
		old, _ := os.ReadFile(path)
		before := bytes.Count(old, []byte("\n")) - 1
		switch {
		case n == 0:
			res.Err = fmt.Errorf("the answer has no rows")
		case n*2 < before:
			res.Err = fmt.Errorf("the answer has %d rows and the file %d: left as it is", n, before)
		case bytes.Equal(old, text):
		default:
			tmp := path + ".tmp"
			if err := os.WriteFile(tmp, text, 0o644); err != nil {
				res.Err = err
			} else if err := os.Rename(tmp, path); err != nil {
				res.Err = err
			} else {
				res.Changed = true
			}
		}
		out = append(out, res)
	}
	return out
}

// MunicipalSnapshotResult is what the snapshot did for one country.
type MunicipalSnapshotResult struct {
	Country string
	// Rows is how many rows the answer had.
	Rows int
	// Changed says that the file was written: the answer was not what it had.
	Changed bool
	// Err is why the file was left as it was, if it was.
	Err error
}
