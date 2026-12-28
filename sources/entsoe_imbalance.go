package sources

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

// imbalanceDocument is the part of a Balancing_MarketDocument with imbalance
// prices that we read. A point carries the price and which imbalance it is
// for: A04 a surplus, A05 a shortage. Most areas price both the same.
type imbalanceDocument struct {
	XMLName    xml.Name
	TimeSeries []struct {
		Currency string `xml:"currency_Unit.name"`
		Periods  []struct {
			TimeInterval TimeInterval `xml:"timeInterval"`
			Resolution   string       `xml:"resolution"`
			Points       []struct {
				Position int     `xml:"position"`
				Amount   float64 `xml:"imbalance_Price.amount"`
				Category string  `xml:"imbalance_Price.category"`
			} `xml:"Point"`
		} `xml:"Period"`
	} `xml:"TimeSeries"`
}

// parseImbalanceDocuments turns the XML documents of one answer into a
// time-ordered price series in the currency they are published in. Where a
// slot has a price per imbalance direction, the value is their mean.
func parseImbalanceDocuments(docs [][]byte) (points []SeriesPoint, currency string, err error) {
	byCategory := make(map[string][]Period)
	for _, body := range docs {
		var doc imbalanceDocument
		if err := xml.Unmarshal(body, &doc); err != nil {
			return nil, "", fmt.Errorf("failed to parse XML response: %w", err)
		}
		if doc.XMLName.Local == "Acknowledgement_MarketDocument" {
			continue // "No matching data found"
		}
		for _, ts := range doc.TimeSeries {
			if ts.Currency != "" {
				if currency != "" && ts.Currency != currency {
					return nil, "", fmt.Errorf("imbalance prices in both %s and %s", currency, ts.Currency)
				}
				currency = ts.Currency
			}
			for _, p := range ts.Periods {
				split := make(map[string][]Point)
				for _, pt := range p.Points {
					split[pt.Category] = append(split[pt.Category], Point{Position: pt.Position, Price: pt.Amount})
				}
				for category, pts := range split {
					byCategory[category] = append(byCategory[category], Period{
						TimeInterval: p.TimeInterval, Resolution: p.Resolution, Points: pts,
					})
				}
			}
		}
	}

	sum := make(map[time.Time]float64)
	count := make(map[time.Time]int)
	for _, periods := range byCategory {
		for _, pt := range expandPeriods(periods, true) {
			sum[pt.Timestamp] += pt.Value
			count[pt.Timestamp]++
		}
	}
	for ts, total := range sum {
		points = append(points, SeriesPoint{Timestamp: ts, Value: total / float64(count[ts])})
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Timestamp.Before(points[j].Timestamp) })
	return points, currency, nil
}

// unzipDocuments returns the files of a ZIP archive, or the body itself when
// it is not one: imbalance prices arrive zipped, "no data" as plain XML.
func unzipDocuments(body []byte) ([][]byte, error) {
	if !bytes.HasPrefix(body, []byte("PK")) {
		return [][]byte{body}, nil
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("failed to open ZIP response: %w", err)
	}
	var docs [][]byte
	for _, f := range archive.File {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("failed to open %s: %w", f.Name, err)
		}
		// Bounded: a year of quarter-hourly prices is a few megabytes.
		doc, err := io.ReadAll(io.LimitReader(rc, 64<<20))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", f.Name, err)
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// GetImbalancePrices returns an area's imbalance prices (ENTSO-E document
// A85) per MWh, and the currency they are published in.
func (s *EntsoeService) GetImbalancePrices(areaEIC string, start, end time.Time) ([]SeriesPoint, string, error) {
	url := fmt.Sprintf("%s?securityToken=%s&documentType=A85&controlArea_Domain=%s&periodStart=%s&periodEnd=%s",
		EntsoeAPIBase, s.apiToken, areaEIC,
		start.UTC().Format("200601021504"), end.UTC().Format("200601021504"))
	resp, err := s.Get(url)
	if err != nil {
		return nil, "", fmt.Errorf("failed to fetch ENTSO-E data: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var doc seriesDocument
		if xml.Unmarshal(body, &doc) == nil && doc.XMLName.Local == "Acknowledgement_MarketDocument" {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("ENTSO-E API error (status %d): %s", resp.StatusCode, truncateForLog(string(body)))
	}
	docs, err := unzipDocuments(body)
	if err != nil {
		return nil, "", err
	}
	return parseImbalanceDocuments(docs)
}
