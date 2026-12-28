package sources

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"
)

// One hour of quarter-hourly imbalance prices as ENTSO-E publishes them: the
// third quarter is left out (same price as the second), and the last one has
// a price for a surplus (A04) and another for a shortage (A05).
const imbalanceDoc = `<?xml version="1.0" encoding="UTF-8"?>
<Balancing_MarketDocument xmlns="urn:iec62325.351:tc57wg16:451-6:balancingdocument:4:1">
  <TimeSeries>
    <businessType>A19</businessType>
    <currency_Unit.name>PLN</currency_Unit.name>
    <price_Measure_Unit.name>MWH</price_Measure_Unit.name>
    <curveType>A03</curveType>
    <Period>
      <timeInterval><start>2026-11-12T10:00Z</start><end>2026-11-12T11:00Z</end></timeInterval>
      <resolution>PT15M</resolution>
      <Point><position>1</position><imbalance_Price.amount>400</imbalance_Price.amount><imbalance_Price.category>A04</imbalance_Price.category></Point>
      <Point><position>1</position><imbalance_Price.amount>400</imbalance_Price.amount><imbalance_Price.category>A05</imbalance_Price.category></Point>
      <Point><position>2</position><imbalance_Price.amount>200</imbalance_Price.amount><imbalance_Price.category>A04</imbalance_Price.category></Point>
      <Point><position>2</position><imbalance_Price.amount>200</imbalance_Price.amount><imbalance_Price.category>A05</imbalance_Price.category></Point>
      <Point><position>4</position><imbalance_Price.amount>100</imbalance_Price.amount><imbalance_Price.category>A04</imbalance_Price.category></Point>
      <Point><position>4</position><imbalance_Price.amount>300</imbalance_Price.amount><imbalance_Price.category>A05</imbalance_Price.category></Point>
    </Period>
  </TimeSeries>
</Balancing_MarketDocument>`

func TestParseImbalanceDocumentsFillsGapsAndAveragesDirections(t *testing.T) {
	points, currency, err := parseImbalanceDocuments([][]byte{[]byte(imbalanceDoc)})
	if err != nil {
		t.Fatal(err)
	}
	if currency != "PLN" {
		t.Errorf("currency = %q, want PLN", currency)
	}
	want := []float64{400, 200, 200, 200}
	if len(points) != len(want) {
		t.Fatalf("got %d points, want %d: %+v", len(points), len(want), points)
	}
	start := mustTime(t, "2026-11-12T10:00:00Z")
	for i, p := range points {
		if !p.Timestamp.Equal(start.Add(time.Duration(i)*15*time.Minute)) || p.Value != want[i] {
			t.Errorf("point %d = %+v, want %v", i, p, want[i])
		}
	}
}

func TestParseImbalanceDocumentsTreatsAcknowledgementAsNoData(t *testing.T) {
	doc := `<Acknowledgement_MarketDocument><Reason><text>No matching data found</text></Reason></Acknowledgement_MarketDocument>`
	points, _, err := parseImbalanceDocuments([][]byte{[]byte(doc)})
	if err != nil || len(points) != 0 {
		t.Fatalf("got %v, %v; want no points and no error", points, err)
	}
}

func TestUnzipDocumentsReadsArchiveAndPlainBody(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("001-IMBALANCE_PRICES.xml")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte(imbalanceDoc))
	w.Close()

	docs, err := unzipDocuments(buf.Bytes())
	if err != nil || len(docs) != 1 || string(docs[0]) != imbalanceDoc {
		t.Fatalf("zip: got %d docs, err %v", len(docs), err)
	}
	docs, err = unzipDocuments([]byte("<x/>"))
	if err != nil || len(docs) != 1 || string(docs[0]) != "<x/>" {
		t.Fatalf("plain: got %v, err %v", docs, err)
	}
}
