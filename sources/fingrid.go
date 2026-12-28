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

// Finland in real time, from Fingrid's open data (data.fingrid.fi, licence
// CC BY 4.0): generation per kind of source, consumption, the flow on each
// border and on the internal north–south cut P1.
//
// The API takes a key in the x-api-key header and allows 10 000 requests a
// day and one request every two seconds per key. All series can be asked for
// in one request (/api/data?datasets=…). Most of them get a new value every
// three minutes. A request for more history may need a few pages; requests
// are never closer than fingridRequestGap.

// FingridDataset is one of the series fetched.
type FingridDataset struct {
	ID int
	// Key is the name the value has in the API answer of this app.
	Key string
}

// Generation per kind of source. Fingrid has no measured solar power (only a
// forecast, dataset 248), so there is none here.
var FingridGeneration = []FingridDataset{
	{188, "nuclear"},
	{191, "hydro"},
	{181, "wind"},
	{201, "chp_district"},
	{202, "chp_industry"},
	{205, "other"},
}

const (
	FingridTotalGeneration = 192
	FingridConsumption     = 193
	// FingridCutP1 is the flow across the cut between northern and southern
	// Finland, one value a minute, in MWh/h.
	FingridCutP1 = 30
)

// FingridBorders are the connections out of Finland, and Sweden–Åland. The
// value of 89 is in MWh/h, the others in MW; over the three minutes a value
// stands for they are the same number.
var FingridBorders = []FingridDataset{
	{87, "SE1"},
	{89, "SE3"},
	{180, "EE"},
	{187, "NO4"},
	{90, "AX"},
}

// FingridDatasetIDs is every series: the totals, the cut, each kind of
// generation and each border.
func FingridDatasetIDs() []int {
	ids := []int{FingridTotalGeneration, FingridConsumption, FingridCutP1}
	for _, d := range FingridGeneration {
		ids = append(ids, d.ID)
	}
	for _, d := range FingridBorders {
		ids = append(ids, d.ID)
	}
	return ids
}

const (
	fingridBaseURL = "https://data.fingrid.fi/api"
	// fingridRequestGap is the least time between two requests: the API
	// allows one every two seconds.
	fingridRequestGap = 2500 * time.Millisecond
	// fingridPageSize is the most rows the API gives in one page.
	fingridPageSize = 20000
	// fingridMaxPages bounds one fetch: a day of all series is one page.
	fingridMaxPages = 5
)

// FingridClient asks Fingrid's API, one request at a time.
type FingridClient struct {
	apiKey  string
	baseURL string
	client  *http.Client
	gap     time.Duration
	lastReq time.Time
}

// NewFingridClient creates the client for a key.
func NewFingridClient(apiKey string) *FingridClient {
	return &FingridClient{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: fingridBaseURL,
		client:  &http.Client{Timeout: 30 * time.Second},
		gap:     fingridRequestGap,
	}
}

// Enabled reports whether a key is set.
func (s *FingridClient) Enabled() bool {
	return s.apiKey != ""
}

// FingridPoint is one value of one series.
type FingridPoint struct {
	DatasetID int
	Start     time.Time
	Value     float64
}

// fingridPage is the answer of /api/data and /api/datasets/{id}/data.
type fingridPage struct {
	Data []struct {
		DatasetID int      `json:"datasetId"`
		StartTime string   `json:"startTime"`
		Value     *float64 `json:"value"`
	} `json:"data"`
	Pagination struct {
		NextPage *int `json:"nextPage"`
	} `json:"pagination"`
}

// parseFingridTime reads the API's timestamps, which come with seven
// fractional digits ("2023-06-28T12:15:00.0000000+00:00") or with none
// ("2023-06-28T12:15:00.000Z").
func parseFingridTime(text string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, text)
}

// parseFingridPage turns one page into points and the number of the next
// page (0 when it was the last). Rows without a value are left out.
func parseFingridPage(body []byte) ([]FingridPoint, int, error) {
	var page fingridPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, 0, fmt.Errorf("parse Fingrid answer: %w", err)
	}
	points := make([]FingridPoint, 0, len(page.Data))
	for _, row := range page.Data {
		if row.Value == nil {
			continue
		}
		t, err := parseFingridTime(row.StartTime)
		if err != nil {
			continue
		}
		points = append(points, FingridPoint{DatasetID: row.DatasetID, Start: t.UTC(), Value: *row.Value})
	}
	next := 0
	if page.Pagination.NextPage != nil {
		next = *page.Pagination.NextPage
	}
	return points, next, nil
}

// Fetch returns the values of the given series between start and end.
func (s *FingridClient) Fetch(ids []int, start, end time.Time) ([]FingridPoint, error) {
	idTexts := make([]string, len(ids))
	for i, id := range ids {
		idTexts[i] = strconv.Itoa(id)
	}
	var all []FingridPoint
	for page := 1; page != 0 && page <= fingridMaxPages; {
		query := url.Values{
			"datasets":  {strings.Join(idTexts, ",")},
			"startTime": {start.UTC().Format("2006-01-02T15:04:05Z")},
			"endTime":   {end.UTC().Format("2006-01-02T15:04:05Z")},
			"format":    {"json"},
			"pageSize":  {strconv.Itoa(fingridPageSize)},
			"page":      {strconv.Itoa(page)},
			"sortBy":    {"startTime"},
			"sortOrder": {"asc"},
		}
		body, err := s.get("/data?" + query.Encode())
		if err != nil {
			return all, err
		}
		points, next, err := parseFingridPage(body)
		if err != nil {
			return all, err
		}
		all = append(all, points...)
		page = next
	}
	return all, nil
}

// get makes one request, no sooner than the gap after the one before it.
func (s *FingridClient) get(path string) ([]byte, error) {
	if wait := s.gap - time.Since(s.lastReq); wait > 0 {
		time.Sleep(wait)
	}
	s.lastReq = time.Now()
	req, err := http.NewRequest(http.MethodGet, s.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", s.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// The error of the HTTP client holds the address but never the key,
		// which travels in a header.
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		// 429 is the request limit: the next fetch is three minutes away,
		// which is pause enough.
		return nil, fmt.Errorf("Fingrid answered %d", resp.StatusCode)
	}
	return body, nil
}
