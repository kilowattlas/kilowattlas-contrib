package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Norway's installed solar capacity per municipality, from Elhub's Energy
// Data API (api.elhub.no/energy-data-api, dataset
// INSTALLED_CAPACITY_PER_METERING_POINT_TYPE_GROUP_MUNICIPALITY_DAILY,
// licence CC BY 4.0, credit "Source: Elhub"). Elhub is the hub every
// Norwegian metering point is registered in, so the figures cover all
// installations on the grid: plain production points (E18) and those of
// customers who both use and produce (E19, most roofs). They are summed here.
// One figure per municipality and day, in kW, a few days behind. Elhub does
// not say whether it is panel or inverter capacity, and gives no number of
// installations.
//
// The API needs no key. A request covers at most one month.

const elhubCapacityURL = "https://api.elhub.no/energy-data/v0/municipalities"

const elhubCapacityDataset = "INSTALLED_CAPACITY_PER_METERING_POINT_TYPE_GROUP_MUNICIPALITY_DAILY"

// ElhubCapacityClient asks the dataset.
type ElhubCapacityClient struct {
	baseURL string
	client  *http.Client
	now     func() time.Time
}

// NewElhubCapacityClient creates the client.
func NewElhubCapacityClient() *ElhubCapacityClient {
	return &ElhubCapacityClient{baseURL: elhubCapacityURL, client: &http.Client{Timeout: 60 * time.Second}, now: time.Now}
}

// Fetch asks for the last week and gives its newest day.
func (s *ElhubCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	// The API takes Norwegian time with its offset; the day is all that
	// matters here, so winter time is written all year.
	end := s.now().In(time.FixedZone("CET", 3600))
	q := url.Values{}
	q.Set("dataset", elhubCapacityDataset)
	q.Set("productionGroup", "solar")
	q.Set("startDate", end.AddDate(0, 0, -7).Format(time.RFC3339))
	q.Set("endDate", end.Format(time.RFC3339))
	req, err := http.NewRequest(http.MethodGet, s.baseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// A week of every municipality is under 1 MB.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	return ParseElhubCapacity(body)
}

// ParseElhubCapacity reads an answer of the dataset into the figures of its
// newest day: per municipality the sum of its solar rows (E18 and E19), in
// MW. A municipality without a solar row that day is left out, not stored as
// 0, and so is an id that is not a municipality number (four digits).
func ParseElhubCapacity(body []byte) ([]MunicipalCapacity, error) {
	var page struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				Rows []struct {
					Day   int      `json:"usageDateId"`
					Group string   `json:"productionGroup"`
					KW    *float64 `json:"installedCapacity"`
				} `json:"installedCapacityPerMeteringPointTypeGroupMunicipalityDaily"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, err
	}
	newest := 0
	for _, m := range page.Data {
		for _, r := range m.Attributes.Rows {
			if r.Group == "solar" && r.KW != nil && r.Day > newest {
				newest = r.Day
			}
		}
	}
	if newest == 0 {
		return nil, nil
	}
	asOf, err := time.Parse("20060102", strconv.Itoa(newest))
	if err != nil {
		return nil, fmt.Errorf("usageDateId %d is not a day", newest)
	}
	var out []MunicipalCapacity
	for _, m := range page.Data {
		if !norwegianMunicipality(m.ID) {
			continue
		}
		kw, found := 0.0, false
		for _, r := range m.Attributes.Rows {
			if r.Day == newest && r.Group == "solar" && r.KW != nil {
				kw += *r.KW
				found = true
			}
		}
		if found {
			out = append(out, MunicipalCapacity{Country: "NO", Municipality: m.ID, Kind: "solar", MW: kw / 1000, AsOf: asOf})
		}
	}
	return out, nil
}

func norwegianMunicipality(no string) bool {
	if len(no) != 4 {
		return false
	}
	for _, d := range no {
		if d < '0' || d > '9' {
			return false
		}
	}
	return true
}
