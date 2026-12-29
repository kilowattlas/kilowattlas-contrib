package sources

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// France's installed solar capacity per commune, from the national register
// of generation and storage installations ("Registre national des
// installations de production et de stockage d'électricité", kept by RTE
// with Enedis, EDF SEI and the local grid operators, published on Open Data
// Réseaux Énergies; licence "Licence Ouverte v2.0 (Etalab)", credit "RTE,
// Enedis, EDF SEI, ELD"). Monthly, about seven weeks after the month's end.
//
// The register lists every installation of 36 kW and more, and the smaller
// ones summed per commune. The fetcher asks the portal for the sum per
// commune (one answer of about 500 kB). The capacity is the register's
// "puissance active maximum installée" (kW); it does not say whether of the
// panels or the inverters.
//
// About one hundredth of the capacity has no commune (small installations in
// a commune with too few of them are given per group of communes): it is
// left out. Paris, Lyon and Marseille are given per arrondissement and are
// summed here into the commune (75056, 69123, 13055), which is the boundary
// the map has. The overseas departments are in the answer too.
//
// The API (Opendatasoft Explore v2.1) needs no key.

const odreCapacityURL = "https://odre.opendatasoft.com/api/explore/v2.1/catalog/datasets/registre-national-installation-production-stockage-electricite-agrege"

// ODRECapacityClient asks the register.
type ODRECapacityClient struct {
	baseURL string
	client  *http.Client
}

// NewODRECapacityClient creates the client.
func NewODRECapacityClient() *ODRECapacityClient {
	return &ODRECapacityClient{baseURL: odreCapacityURL, client: &http.Client{Timeout: 2 * time.Minute}}
}

// Fetch asks which month the register is for, then for the sums per commune.
func (s *ODRECapacityClient) Fetch() ([]MunicipalCapacity, error) {
	about, err := s.get("", nil)
	if err != nil {
		return nil, err
	}
	asOf, err := ParseODREAsOf(about)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("where", "filiere='Solaire'")
	q.Set("select", "codeinseecommune,sum(puismaxinstallee) as kw,sum(nbinstallations) as nb")
	q.Set("group_by", "codeinseecommune")
	q.Set("limit", "-1")
	rows, err := s.get("/exports/csv", q)
	if err != nil {
		return nil, err
	}
	return ParseODRECapacity(rows, asOf)
}

func (s *ODRECapacityClient) get(path string, q url.Values) ([]byte, error) {
	address := s.baseURL + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	resp, err := s.client.Get(address)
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
	return body, nil
}

var odreTitleDay = regexp.MustCompile(`au (\d{2})/(\d{2})/(\d{4})`)

// ParseODREAsOf reads the day the register is for out of the dataset's
// description: its title ends "(au 31/10/2026)". The rows have no date.
func ParseODREAsOf(body []byte) (time.Time, error) {
	var about struct {
		Metas struct {
			Default struct {
				Title string `json:"title"`
			} `json:"default"`
		} `json:"metas"`
	}
	if err := json.Unmarshal(body, &about); err != nil {
		return time.Time{}, err
	}
	m := odreTitleDay.FindStringSubmatch(about.Metas.Default.Title)
	if m == nil {
		return time.Time{}, fmt.Errorf("no day in the dataset's title %q", about.Metas.Default.Title)
	}
	return time.Parse("02/01/2006", m[1]+"/"+m[2]+"/"+m[3])
}

// ParseODRECapacity reads the sums per commune (CSV, ";" between the
// fields: codeinseecommune;kw;nb). The row without a commune is left out,
// and so is a code that is not five characters; the arrondissements of
// Paris, Lyon and Marseille are summed into their commune.
func ParseODRECapacity(body []byte, asOf time.Time) ([]MunicipalCapacity, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))))
	r.Comma = ';'
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, name := range head {
		col[strings.TrimSpace(name)] = i
	}
	code, hasCode := col["codeinseecommune"]
	kw, hasKW := col["kw"]
	nb, hasNb := col["nb"]
	if !hasCode || !hasKW {
		return nil, fmt.Errorf("not the columns asked for: %v", head)
	}
	sums := map[string]*MunicipalCapacity{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		commune, ok := frenchCommune(row[code])
		if !ok {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(row[kw]), 64)
		if err != nil || value < 0 {
			continue
		}
		c := sums[commune]
		if c == nil {
			c = &MunicipalCapacity{Country: "FR", Municipality: commune, Kind: "solar", AsOf: asOf}
			sums[commune] = c
		}
		c.MW += value / 1000
		if hasNb {
			if n, err := strconv.ParseFloat(strings.TrimSpace(row[nb]), 64); err == nil && n > 0 {
				c.Units += int(n)
			}
		}
	}
	out := make([]MunicipalCapacity, 0, len(sums))
	for _, c := range sums {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out, nil
}

// frenchCommune gives the commune of an INSEE code: the code itself, or the
// commune an arrondissement of Paris (75101-75120), Lyon (69381-69389) or
// Marseille (13201-13216) is part of.
func frenchCommune(code string) (string, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 5 {
		return "", false
	}
	switch {
	case code >= "75101" && code <= "75120":
		return "75056", true
	case code >= "69381" && code <= "69389":
		return "69123", true
	case code >= "13201" && code <= "13216":
		return "13055", true
	}
	return code, true
}
