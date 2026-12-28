package sources

import (
	"encoding/xml"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// A quarter-hourly price day in which positions 3 and 4 are left out (same
// price as position 2, curve type A03), next to an hourly series for the same
// day that must lose to the finer one.
const mixedPriceDoc = `<?xml version="1.0" encoding="UTF-8"?>
<Publication_MarketDocument xmlns="urn:iec62325.351:tc57wg16:451-3:publicationdocument:7:3">
  <TimeSeries>
    <curveType>A03</curveType>
    <Period>
      <timeInterval><start>2026-11-11T23:00Z</start><end>2026-11-12T01:00Z</end></timeInterval>
      <resolution>PT60M</resolution>
      <Point><position>1</position><price.amount>99</price.amount></Point>
      <Point><position>2</position><price.amount>98</price.amount></Point>
    </Period>
  </TimeSeries>
  <TimeSeries>
    <curveType>A03</curveType>
    <Period>
      <timeInterval><start>2026-11-11T23:00Z</start><end>2026-11-12T01:00Z</end></timeInterval>
      <resolution>PT15M</resolution>
      <Point><position>1</position><price.amount>10.5</price.amount></Point>
      <Point><position>2</position><price.amount>20</price.amount></Point>
      <Point><position>5</position><price.amount>30</price.amount></Point>
      <Point><position>8</position><price.amount>-4.2</price.amount></Point>
    </Period>
  </TimeSeries>
</Publication_MarketDocument>`

func TestParseSeriesDocumentFillsGapsAndPrefersFinestResolution(t *testing.T) {
	points, err := parseSeriesDocument([]byte(mixedPriceDoc), true)
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{10.5, 20, 20, 20, 30, 30, 30, -4.2}
	if len(points) != len(want) {
		t.Fatalf("got %d points, want %d: %+v", len(points), len(want), points)
	}
	start := mustTime(t, "2026-11-11T23:00:00Z")
	for i, p := range points {
		if wantTS := start.Add(time.Duration(i) * 15 * time.Minute); !p.Timestamp.Equal(wantTS) {
			t.Errorf("point %d at %v, want %v", i, p.Timestamp, wantTS)
		}
		if p.Value != want[i] {
			t.Errorf("point %d = %v, want %v", i, p.Value, want[i])
		}
	}
}

func TestParseSeriesDocumentReadsQuantitiesAcrossPeriods(t *testing.T) {
	doc := `<Publication_MarketDocument>
  <TimeSeries>
    <Period>
      <timeInterval><start>2026-11-12T00:00Z</start><end>2026-11-12T02:00Z</end></timeInterval>
      <resolution>PT60M</resolution>
      <Point><position>1</position><quantity>700</quantity></Point>
      <Point><position>2</position><quantity>650</quantity></Point>
    </Period>
    <Period>
      <timeInterval><start>2026-11-12T02:00Z</start><end>2026-11-12T03:00Z</end></timeInterval>
      <resolution>PT60M</resolution>
      <Point><position>1</position><quantity>0</quantity></Point>
    </Period>
  </TimeSeries>
</Publication_MarketDocument>`
	points, err := parseSeriesDocument([]byte(doc), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 3 || points[0].Value != 700 || points[1].Value != 650 || points[2].Value != 0 {
		t.Fatalf("unexpected points: %+v", points)
	}
	if !points[2].Timestamp.Equal(mustTime(t, "2026-11-12T02:00:00Z")) {
		t.Fatalf("third point at %v", points[2].Timestamp)
	}
}

func TestParseSeriesDocumentTreatsAcknowledgementAsNoData(t *testing.T) {
	doc := `<Acknowledgement_MarketDocument xmlns="urn:iec62325.351:tc57wg16:451-1:acknowledgementdocument:7:0">
  <Reason><code>999</code><text>No matching data found</text></Reason>
</Acknowledgement_MarketDocument>`
	points, err := parseSeriesDocument([]byte(doc), false)
	if err != nil || points != nil {
		t.Fatalf("got %v, %v; want no points and no error", points, err)
	}
}

func TestInstalledCapacityByTypeReadsOneValuePerType(t *testing.T) {
	const doc = `<GL_MarketDocument>
  <TimeSeries>
    <MktPSRType><psrType>B16</psrType></MktPSRType>
    <Period>
      <timeInterval><start>2025-12-31T23:00Z</start><end>2026-12-31T23:00Z</end></timeInterval>
      <resolution>P1Y</resolution>
      <Point><position>1</position><quantity>4100</quantity></Point>
    </Period>
  </TimeSeries>
  <TimeSeries>
    <MktPSRType><psrType>B19</psrType></MktPSRType>
    <Period>
      <timeInterval><start>2025-12-31T23:00Z</start><end>2026-12-31T23:00Z</end></timeInterval>
      <resolution>P1Y</resolution>
      <Point><position>1</position><quantity>16500</quantity></Point>
    </Period>
  </TimeSeries>
</GL_MarketDocument>`
	var parsed seriesDocument
	if err := xml.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatal(err)
	}
	got := installedCapacityByType(parsed)
	if len(got) != 2 || got["B16"] != 4100 || got["B19"] != 16500 {
		t.Fatalf("capacity = %v", got)
	}
}
