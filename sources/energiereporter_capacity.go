package sources

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Switzerland's installed solar capacity per municipality, from Energie
// Reporter (geoimpact AG with EnergieSchweiz, the Swiss Federal Office of
// Energy's programme; listed on opendata.swiss; licence CC BY 4.0, credit
// "Energie Reporter" as the source with "geoimpact" and "EnergieSchweiz" as
// contributors, and a link to https://www.energiereporter.ch).
//
// The figures are the federal register of electricity production plants
// (Elektrizitätsproduktionsanlagen, Federal Office of Energy) summed per
// municipality: the register itself names a plant's municipality but does
// not give its number. The capacity is of the panels (kWp). The file is
// written again every day; a municipality's figure changes when the register
// does, about once a month.
//
// One file to download (a zip of about 150 kB), no key.

const energieReporterURL = "https://opendata.geoimpact.ch/energiereporter/energyreporter_latest.zip"

// energieReporterFile is the file of the archive with a row per municipality.
const energieReporterFile = "energyreporter_municipality_latest.csv"

// EnergieReporterCapacityClient downloads the file.
type EnergieReporterCapacityClient struct {
	url    string
	client *http.Client
}

// NewEnergieReporterCapacityClient creates the client.
func NewEnergieReporterCapacityClient() *EnergieReporterCapacityClient {
	return &EnergieReporterCapacityClient{url: energieReporterURL, client: &http.Client{Timeout: 60 * time.Second}}
}

// Fetch downloads the archive and reads the municipalities' file in it.
func (s *EnergieReporterCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	resp, err := s.client.Get(s.url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	for _, f := range archive.File {
		if f.Name != energieReporterFile {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		rows, err := io.ReadAll(io.LimitReader(r, 32<<20))
		if err != nil {
			return nil, err
		}
		return ParseEnergieReporterCapacity(rows)
	}
	return nil, fmt.Errorf("no %s in the archive", energieReporterFile)
}

// ParseEnergieReporterCapacity reads the municipalities' file (CSV) into
// their solar figures. The code is the municipality's number of the Federal
// Statistical Office (BFS-Nummer) without leading zeros, as on its boundary
// in OpenStreetMap (swisstopo:BFS_NUMMER). The day the figures are for is
// the newest day any municipality's solar figure changed. A municipality
// without a figure is left out.
func ParseEnergieReporterCapacity(body []byte) ([]MunicipalCapacity, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))))
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, name := range head {
		col[strings.TrimSpace(name)] = i
	}
	code, hasCode := col["bfs_nr"]
	kwp, hasKWp := col["solar_power_installed_kwp"]
	changed, hasChanged := col["solar_potential_usage_last_change"]
	if !hasCode || !hasKWp || !hasChanged {
		return nil, fmt.Errorf("not the municipalities' file: no bfs_nr, solar_power_installed_kwp or solar_potential_usage_last_change")
	}
	var out []MunicipalCapacity
	var asOf time.Time
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if day, err := time.Parse("2006-01-02", strings.TrimSpace(row[changed])); err == nil && day.After(asOf) {
			asOf = day
		}
		number, err := strconv.Atoi(strings.TrimSpace(row[code]))
		if err != nil || number <= 0 {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(row[kwp]), 64)
		if err != nil || value <= 0 {
			continue
		}
		out = append(out, MunicipalCapacity{Country: "CH", Municipality: strconv.Itoa(number), Kind: "solar", MW: value / 1000})
	}
	if len(out) > 0 && asOf.IsZero() {
		return nil, fmt.Errorf("no day in solar_potential_usage_last_change")
	}
	for i := range out {
		out[i].AsOf = asOf
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out, nil
}
