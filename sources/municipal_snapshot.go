package sources

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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

// MunicipalSnapshotURL is where the snapshot's files are read from: this
// repository's main branch.
const MunicipalSnapshotURL = "https://raw.githubusercontent.com/kilowattlas/kilowattlas-contrib/main/data/municipal_capacity/"

// ErrNoMunicipalSnapshot says that the snapshot has no file of the country:
// its fetcher is newer than the last run.
var ErrNoMunicipalSnapshot = errors.New("the snapshot has no file of the country")

// MunicipalSnapshotClient reads a country's figures from the snapshot, one
// small request and no publisher asked.
type MunicipalSnapshotClient struct {
	// BaseURL is the folder of the files, ending with a slash.
	BaseURL string
	client  *http.Client
}

// NewMunicipalSnapshotClient creates the client, of the files in this repository.
func NewMunicipalSnapshotClient() *MunicipalSnapshotClient {
	return &MunicipalSnapshotClient{BaseURL: MunicipalSnapshotURL, client: &http.Client{Timeout: 60 * time.Second}}
}

// Fetch gives the country's rows as its file has them, or
// ErrNoMunicipalSnapshot if there is no such file.
func (s *MunicipalSnapshotClient) Fetch(country string) ([]MunicipalCapacity, error) {
	resp, err := s.client.Get(s.BaseURL + strings.ToLower(country) + ".csv")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNoMunicipalSnapshot
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	rows, err := ParseMunicipalCapacityCSV(body)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Country != country {
			return nil, fmt.Errorf("the file of %s has a row of %q", country, r.Country)
		}
	}
	return rows, nil
}

// ParseMunicipalCapacityCSV reads a snapshot file back into its rows: what
// MunicipalCapacityCSV wrote. A file with other columns, or a row that
// cannot be read, is an error: half a country is worse than yesterday's.
func ParseMunicipalCapacityCSV(body []byte) ([]MunicipalCapacity, error) {
	r := csv.NewReader(bytes.NewReader(body))
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	if strings.Join(head, ",") != strings.Join(municipalSnapshotHead, ",") {
		return nil, fmt.Errorf("not a snapshot file: the columns are %v", head)
	}
	var out []MunicipalCapacity
	for line := 2; ; line++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		mw, err := strconv.ParseFloat(row[3], 64)
		if err != nil || mw < 0 || row[0] == "" || row[1] == "" || row[2] == "" {
			return nil, fmt.Errorf("row %d: %v", line, row)
		}
		units := 0
		if row[4] != "" {
			if units, err = strconv.Atoi(row[4]); err != nil {
				return nil, fmt.Errorf("row %d: units %q", line, row[4])
			}
		}
		day, err := time.Parse("2006-01-02", row[5])
		if err != nil {
			return nil, fmt.Errorf("row %d: day %q", line, row[5])
		}
		out = append(out, MunicipalCapacity{Country: row[0], Municipality: row[1], Kind: row[2], MW: mw, Units: units, AsOf: day})
	}
	return out, nil
}
