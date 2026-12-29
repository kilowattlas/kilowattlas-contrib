package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The Netherlands' installed solar capacity per municipality, from Statistics
// Netherlands (CBS StatLine, table 85005NED "Zonnestroom; vermogen en
// vermogensklasse, bedrijven en woningen, regio", licence CC BY 4.0, credit
// "Source: CBS"): installations, panel capacity (kWp) and inverter capacity
// (kW) in each municipality, homes and businesses together. Published twice
// a year: every year at its end, and the running year up to its last counted
// quarter.
//
// The inverter capacity is what is stored: it is what an installation can
// feed into the grid, as the other countries' figures are. The panels
// together are about a tenth more.
//
// The API (OData) needs no key.

const cbsCapacityURL = "https://opendata.cbs.nl/ODataApi/odata/85005NED"

// cbsAllSectors is the table's row for homes and every kind of business together.
const cbsAllSectors = "E007161"

// CBSCapacityClient asks the table.
type CBSCapacityClient struct {
	baseURL string
	client  *http.Client
}

// NewCBSCapacityClient creates the client.
func NewCBSCapacityClient() *CBSCapacityClient {
	return &CBSCapacityClient{baseURL: cbsCapacityURL, client: &http.Client{Timeout: 60 * time.Second}}
}

// Fetch asks which periods the table has, then for every region in the newest.
func (s *CBSCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	periods, err := s.get("/Perioden", url.Values{})
	if err != nil {
		return nil, err
	}
	key, asOf, err := ParseCBSNewestPeriod(periods)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("$filter", fmt.Sprintf("SectorEnVermogensklasse eq '%s' and Perioden eq '%s'", cbsAllSectors, key))
	q.Set("$select", "RegioS,Installaties_1,OpgesteldVermogenOmvormers_3")
	rows, err := s.get("/TypedDataSet", q)
	if err != nil {
		return nil, err
	}
	return ParseCBSCapacity(rows, asOf)
}

func (s *CBSCapacityClient) get(path string, q url.Values) ([]byte, error) {
	q.Set("$format", "json")
	req, err := http.NewRequest(http.MethodGet, s.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// One period of every region is under 100 kB.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	return body, nil
}

var (
	cbsYearKey = regexp.MustCompile(`^(\d{4})JJ00$`)
	cbsQuarter = regexp.MustCompile(`Q([1-4])`)
)

// ParseCBSNewestPeriod reads the table's list of periods into the key of the
// newest one and the day its figures are for: the end of the year, or of the
// quarter its title names ("2026 t/m Q2" is the year up to the end of June).
func ParseCBSNewestPeriod(body []byte) (key string, asOf time.Time, err error) {
	var page struct {
		Value []struct {
			Key   string `json:"Key"`
			Title string `json:"Title"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return "", time.Time{}, err
	}
	for _, p := range page.Value {
		m := cbsYearKey.FindStringSubmatch(strings.TrimSpace(p.Key))
		if m == nil {
			continue
		}
		year, _ := strconv.Atoi(m[1])
		day := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
		if q := cbsQuarter.FindStringSubmatch(p.Title); q != nil {
			quarter, _ := strconv.Atoi(q[1])
			// The last day of the quarter: the day before the next one starts.
			day = time.Date(year, time.Month(quarter*3+1), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
		}
		if day.After(asOf) {
			key, asOf = strings.TrimSpace(p.Key), day
		}
	}
	if key == "" {
		return "", time.Time{}, fmt.Errorf("no yearly period in the table's list")
	}
	return key, asOf, nil
}

// ParseCBSCapacity reads the rows of one period into the municipalities'
// figures. Only municipalities are kept ("GM" and four digits; provinces, the
// country and "GM0000", installations of unknown place, are not), and one
// without a figure is left out, not stored as 0. The code is written without
// "GM", as on the municipality's boundary in OpenStreetMap (ref:gemeentecode).
func ParseCBSCapacity(body []byte, asOf time.Time) ([]MunicipalCapacity, error) {
	var page struct {
		Value []struct {
			Region   string   `json:"RegioS"`
			Units    *float64 `json:"Installaties_1"`
			Inverter *float64 `json:"OpgesteldVermogenOmvormers_3"`
		} `json:"value"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, err
	}
	var out []MunicipalCapacity
	for _, r := range page.Value {
		code, ok := dutchMunicipality(r.Region)
		if !ok || r.Inverter == nil {
			continue
		}
		c := MunicipalCapacity{Country: "NL", Municipality: code, Kind: "solar", MW: *r.Inverter / 1000, AsOf: asOf}
		if r.Units != nil {
			c.Units = int(*r.Units)
		}
		out = append(out, c)
	}
	return out, nil
}

// dutchMunicipality gives the four digits of a region key like "GM0363".
func dutchMunicipality(region string) (string, bool) {
	region = strings.TrimSpace(region)
	if len(region) != 6 || !strings.HasPrefix(region, "GM") || region == "GM0000" {
		return "", false
	}
	for _, d := range region[2:] {
		if d < '0' || d > '9' {
			return "", false
		}
	}
	return region[2:], true
}
