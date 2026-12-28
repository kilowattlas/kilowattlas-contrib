package sources

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

// seriesDocument is any ENTSO-E market document that carries plain time
// series (day-ahead prices A44, physical flows A11, transfer capacities A61).
// The root element is not constrained: a request with no data is answered
// with an Acknowledgement_MarketDocument instead of the requested type.
type seriesDocument struct {
	XMLName    xml.Name
	TimeSeries []struct {
		// Generation documents (A75) only: the production type, and the zone
		// a series is consumption in (pumped storage while pumping).
		PsrType string   `xml:"MktPSRType>psrType"`
		OutZone string   `xml:"outBiddingZone_Domain.mRID"`
		Periods []Period `xml:"Period"`
	} `xml:"TimeSeries"`
}

// SeriesPoint is one value of an ENTSO-E time series. Value is the price
// (EUR/MWh) for price documents and the quantity (MW) for the others.
type SeriesPoint struct {
	Timestamp time.Time
	Value     float64
}

// parseSeriesDocument turns an ENTSO-E document into a flat, time-ordered
// series.
//
//   - A document may hold several periods and resolutions. Where periods
//     overlap, the finest resolution wins and, at equal resolution, the first
//     one in the document (ENTSO-E lists the primary auction sequence first).
//   - Series use the variable-sized-block curve (A03): a position whose value
//     equals the previous one is left out. Those positions are filled in, so
//     every interval of a period has a point.
//
// usePrice selects price.amount over quantity as the value.
func parseSeriesDocument(body []byte, usePrice bool) ([]SeriesPoint, error) {
	var doc seriesDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML response: %w", err)
	}
	if doc.XMLName.Local == "Acknowledgement_MarketDocument" {
		return nil, nil // "No matching data found"
	}

	var periods []Period
	for _, ts := range doc.TimeSeries {
		periods = append(periods, ts.Periods...)
	}
	return expandPeriods(periods, usePrice), nil
}

// parseGenerationDocument turns an "actual generation per type" document
// (A75) into one series per ENTSO-E production type code ("B14", ...), in MW.
// Series that are consumption, not generation, are left out.
func ParseGenerationDocument(body []byte) (map[string][]SeriesPoint, error) {
	var doc seriesDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML response: %w", err)
	}
	if doc.XMLName.Local == "Acknowledgement_MarketDocument" {
		return nil, nil
	}
	byType := make(map[string][]Period)
	for _, ts := range doc.TimeSeries {
		if ts.OutZone != "" || ts.PsrType == "" {
			continue
		}
		byType[ts.PsrType] = append(byType[ts.PsrType], ts.Periods...)
	}
	out := make(map[string][]SeriesPoint, len(byType))
	for psr, periods := range byType {
		out[psr] = expandPeriods(periods, false)
	}
	return out, nil
}

// expandPeriods flattens the periods of one quantity into a time-ordered
// series; see parseSeriesDocument for the rules.
func expandPeriods(raw []Period, usePrice bool) []SeriesPoint {
	type period struct {
		start, end time.Time
		stride     time.Duration
		points     []Point
		order      int
	}
	var periods []period
	for _, p := range raw {
		start, err := time.Parse("2006-01-02T15:04Z", p.TimeInterval.Start)
		if err != nil {
			continue
		}
		end, err := time.Parse("2006-01-02T15:04Z", p.TimeInterval.End)
		if err != nil || !end.After(start) {
			continue
		}
		periods = append(periods, period{start, end, ParsePT(p.Resolution), p.Points, len(periods)})
	}
	sort.SliceStable(periods, func(i, j int) bool {
		if periods[i].stride != periods[j].stride {
			return periods[i].stride < periods[j].stride
		}
		return periods[i].order < periods[j].order
	})

	var out []SeriesPoint
	var accepted []period
	for _, p := range periods {
		overlaps := false
		for _, a := range accepted {
			if p.start.Before(a.end) && a.start.Before(p.end) {
				overlaps = true
				break
			}
		}
		if overlaps || len(p.points) == 0 {
			continue
		}
		accepted = append(accepted, p)

		pts := append([]Point(nil), p.points...)
		sort.Slice(pts, func(i, j int) bool { return pts[i].Position < pts[j].Position })
		slots := int(p.end.Sub(p.start) / p.stride)
		for i, pt := range pts {
			last := slots
			if i+1 < len(pts) {
				last = pts[i+1].Position - 1
			}
			value := pt.Quantity
			if usePrice {
				value = pt.Price
			}
			for pos := pt.Position; pos <= last && pos >= 1; pos++ {
				out = append(out, SeriesPoint{
					Timestamp: p.start.Add(time.Duration(pos-1) * p.stride),
					Value:     value,
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out
}

// fetchSeries runs one ENTSO-E query and parses the answer. params is the
// query string after the security token, e.g. "documentType=A11&in_Domain=…".
func (s *EntsoeService) fetchSeries(params string, start, end time.Time, usePrice bool) ([]SeriesPoint, error) {
	url := fmt.Sprintf("%s?securityToken=%s&%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase, s.apiToken, params,
		start.UTC().Format("200601021504"), end.UTC().Format("200601021504"))

	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch ENTSO-E data: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// ENTSO-E answers "no data" with an acknowledgement document, on
		// some document types with a non-200 status.
		var doc seriesDocument
		if xml.Unmarshal(body, &doc) == nil && doc.XMLName.Local == "Acknowledgement_MarketDocument" {
			return nil, nil
		}
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, truncateForLog(string(body)))
	}
	return parseSeriesDocument(body, usePrice)
}

func truncateForLog(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// GetPhysicalFlows returns the measured cross-border physical flow, in MW,
// from fromEIC into toEIC (ENTSO-E document A11). The opposite direction is
// a separate series.
func (s *EntsoeService) GetPhysicalFlows(fromEIC, toEIC string, start, end time.Time) ([]SeriesPoint, error) {
	return s.fetchSeries(fmt.Sprintf("documentType=A11&in_Domain=%s&out_Domain=%s", toEIC, fromEIC), start, end, false)
}

// GetDayAheadTransferCapacity returns the forecast day-ahead net transfer
// capacity, in MW, from fromEIC into toEIC (ENTSO-E document A61, contract
// type A01). Borders inside a flow-based capacity region usually publish
// none.
func (s *EntsoeService) GetDayAheadTransferCapacity(fromEIC, toEIC string, start, end time.Time) ([]SeriesPoint, error) {
	return s.fetchSeries(fmt.Sprintf("documentType=A61&contract_MarketAgreement.Type=A01&in_Domain=%s&out_Domain=%s", toEIC, fromEIC), start, end, false)
}

// GetActualLoad returns a bidding zone's actual total load (consumption), in
// MW (ENTSO-E document A65, realised).
func (s *EntsoeService) GetActualLoad(zoneEIC string, start, end time.Time) ([]SeriesPoint, error) {
	return s.fetchSeries(fmt.Sprintf("documentType=A65&processType=A16&outBiddingZone_Domain=%s", zoneEIC), start, end, false)
}

// GetActualGeneration returns a bidding zone's actual generation per ENTSO-E
// production type code, in MW (document A75, realised).
func (s *EntsoeService) GetActualGeneration(zoneEIC string, start, end time.Time) (map[string][]SeriesPoint, error) {
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A75&processType=A16&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase, s.apiToken, zoneEIC,
		start.UTC().Format("200601021504"), end.UTC().Format("200601021504"))
	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch ENTSO-E data: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var doc seriesDocument
		if xml.Unmarshal(body, &doc) == nil && doc.XMLName.Local == "Acknowledgement_MarketDocument" {
			return nil, nil
		}
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, truncateForLog(string(body)))
	}
	return ParseGenerationDocument(body)
}

// GetInstalledGenerationCapacity returns a bidding zone's installed capacity
// per ENTSO-E production type code, in MW, for the year `at` falls in
// (document A68). The document holds one yearly value per type.
func (s *EntsoeService) GetInstalledGenerationCapacity(zoneEIC string, at time.Time) (map[string]float64, error) {
	start := time.Date(at.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A68&processType=A33&in_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase, s.apiToken, zoneEIC,
		start.Format("200601021504"), start.AddDate(1, 0, 0).Format("200601021504"))
	resp, err := s.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch ENTSO-E data: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	var doc seriesDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse XML response: %w", err)
	}
	if doc.XMLName.Local == "Acknowledgement_MarketDocument" {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, truncateForLog(string(body)))
	}
	return installedCapacityByType(doc), nil
}

// installedCapacityByType reads the one value each production type has in an
// installed-capacity document. (Not expandPeriods: the period is a year long
// and would be spread over every hour of it.)
func installedCapacityByType(doc seriesDocument) map[string]float64 {
	out := make(map[string]float64)
	for _, ts := range doc.TimeSeries {
		if ts.PsrType == "" || len(ts.Periods) == 0 || len(ts.Periods[0].Points) == 0 {
			continue
		}
		out[ts.PsrType] += ts.Periods[0].Points[0].Quantity
	}
	return out
}
