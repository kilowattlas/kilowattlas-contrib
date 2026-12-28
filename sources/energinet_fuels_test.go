package sources

import (
	"testing"
	"time"
)

func TestParseEnerginetFuels(t *testing.T) {
	body := []byte(`{"records":[
		{"TimeUTC":"2026-12-28T18:00:00","PriceArea":"DK2","Biomass":428.78,"Biogas":3.53,"Waste":90.6,
		 "FossilGas":5.11,"FossilOil":null,"FossilHardCoal":0.0},
		{"TimeUTC":"2026-12-28T18:00:00","PriceArea":"SE4","Biomass":1}
	]}`)
	points, err := ParseEnerginetFuels(body)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]float64)
	for _, p := range points {
		if p.Zone != "DK2" || !p.Start.Equal(time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)) {
			t.Errorf("unexpected point %+v", p)
		}
		got[p.Fuel] = p.MW
	}
	if len(points) != 4 { // biomass, waste, gas, coal; oil is null
		t.Fatalf("got %d points: %v", len(points), got)
	}
	if mw := got["biomass"]; mw < 432.30 || mw > 432.32 {
		t.Errorf("biomass %v, want biomass and biogas together (432.31)", mw)
	}
	if _, ok := got["oil"]; ok {
		t.Error("a null value must be left out")
	}
	if mw, ok := got["coal"]; !ok || mw != 0 {
		t.Errorf("coal %v %v, want a reported 0 kept", mw, ok)
	}
}
