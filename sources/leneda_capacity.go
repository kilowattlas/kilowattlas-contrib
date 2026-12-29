package sources

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Luxembourg's installed solar capacity per commune, from Leneda, the
// national energy data platform run by Creos, the transmission grid's
// operator (dataset "La production d'énergie électrique au Luxembourg" on
// data.public.lu, licence CC0). Weekly: a file of every commune with the
// number of producers and their capacity (kW) per kind of source. The
// dataset does not say whether the capacity is of the panels or the
// inverters.
//
// The file's name has the week's date in it, so the fetcher first asks the
// portal for the dataset's files and takes the newest per commune.
//
// The portal's API (udata) needs no key.

const lenedaDatasetURL = "https://data.public.lu/api/1/datasets/la-production-denergie-electrique-au-luxembourg/"

// LenedaCapacityClient asks the portal.
type LenedaCapacityClient struct {
	datasetURL string
	client     *http.Client
}

// NewLenedaCapacityClient creates the client.
func NewLenedaCapacityClient() *LenedaCapacityClient {
	return &LenedaCapacityClient{datasetURL: lenedaDatasetURL, client: &http.Client{Timeout: 60 * time.Second}}
}

// Fetch asks for the dataset's files, then for the newest one per commune.
func (s *LenedaCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	about, err := s.get(s.datasetURL)
	if err != nil {
		return nil, err
	}
	link, asOf, err := ParseLenedaNewestFile(about)
	if err != nil {
		return nil, err
	}
	rows, err := s.get(link)
	if err != nil {
		return nil, err
	}
	return ParseLenedaCapacity(rows, asOf)
}

func (s *LenedaCapacityClient) get(address string) ([]byte, error) {
	resp, err := s.client.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// The dataset's description is about 20 kB, the file about 10 kB.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	return body, nil
}

var lenedaCommuneFile = regexp.MustCompile(`weekly-(\d{4}-\d{2}-\d{2})-commune\.csv$`)

// ParseLenedaNewestFile finds, in the portal's description of the dataset,
// the newest weekly file per commune: its address and the day in its name.
func ParseLenedaNewestFile(body []byte) (link string, asOf time.Time, err error) {
	var about struct {
		Resources []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(body, &about); err != nil {
		return "", time.Time{}, err
	}
	for _, r := range about.Resources {
		m := lenedaCommuneFile.FindStringSubmatch(strings.TrimSpace(r.Title))
		if m == nil || r.URL == "" {
			continue
		}
		day, err := time.Parse("2006-01-02", m[1])
		if err == nil && day.After(asOf) {
			link, asOf = r.URL, day
		}
	}
	if link == "" {
		return "", time.Time{}, fmt.Errorf("no weekly file per commune among the dataset's %d files", len(about.Resources))
	}
	return link, asOf, nil
}

const (
	lenedaCode  = "LAU2"
	lenedaUnits = "Installation photovoltaïque Producteur [#]"
	lenedaKW    = "Installation photovoltaïque Performance [kW]"
)

// ParseLenedaCapacity reads the file per commune into the communes' solar
// figures. The code is the commune's LAU2, four digits, as on its boundary
// in OpenStreetMap (ref:lau2). A commune without solar is left out.
func ParseLenedaCapacity(body []byte, asOf time.Time) ([]MunicipalCapacity, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))))
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, name := range head {
		col[strings.TrimSpace(name)] = i
	}
	code, hasCode := col[lenedaCode]
	kw, hasKW := col[lenedaKW]
	units, hasUnits := col[lenedaUnits]
	if !hasCode || !hasKW {
		return nil, fmt.Errorf("not the file per commune: no column %q or %q", lenedaCode, lenedaKW)
	}
	var out []MunicipalCapacity
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		commune := strings.TrimSpace(row[code])
		value, err := strconv.ParseFloat(strings.TrimSpace(row[kw]), 64)
		if len(commune) != 4 || err != nil || value <= 0 {
			continue
		}
		c := MunicipalCapacity{Country: "LU", Municipality: commune, Kind: "solar", MW: value / 1000, AsOf: asOf}
		if hasUnits {
			if n, err := strconv.Atoi(strings.TrimSpace(row[units])); err == nil && n > 0 {
				c.Units = n
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out, nil
}
