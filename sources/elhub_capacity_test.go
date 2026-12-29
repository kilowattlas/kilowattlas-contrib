package sources

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Rows of a real answer (2026-12-29), cut down: Nome with one kind of
// metering point, Oslo with both, a municipality with no rows, one whose
// newest day is missing, and an id that is no municipality number.
const elhubCapacityAnswer = `{"meta":{"created":"2026-12-29T21:09:10+01:00"},"data":[
	{"type":"municipality","id":"4018","attributes":{"municipalityNumber":"4018","name":"Nome","installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[
		{"usageDateId":20261226,"municipalityId":"4018","meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":2975.0},
		{"usageDateId":20261227,"municipalityId":"4018","meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":2980.0}]}},
	{"type":"municipality","id":"0301","attributes":{"municipalityNumber":"0301","name":"Oslo","installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[
		{"usageDateId":20261227,"municipalityId":"0301","meteringPointTypeCode":"E18","productionGroup":"solar","installedCapacity":4524.0},
		{"usageDateId":20261227,"municipalityId":"0301","meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":50000.0},
		{"usageDateId":20261227,"municipalityId":"0301","meteringPointTypeCode":"E18","productionGroup":"hydro","installedCapacity":900.0},
		{"usageDateId":20261227,"municipalityId":"0301","meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":null}]}},
	{"type":"municipality","id":"5601","attributes":{"municipalityNumber":"5601","name":"Alta","installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[]}},
	{"type":"municipality","id":"1101","attributes":{"municipalityNumber":"1101","name":"Eigersund","installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[
		{"usageDateId":20261226,"municipalityId":"1101","meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":1200.0}]}},
	{"type":"municipality","id":"99","attributes":{"installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[
		{"usageDateId":20261227,"meteringPointTypeCode":"E19","productionGroup":"solar","installedCapacity":10.0}]}}
]}`

func TestParseElhubCapacity(t *testing.T) {
	got, err := ParseElhubCapacity([]byte(elhubCapacityAnswer))
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	want := map[string]MunicipalCapacity{
		"4018": {Country: "NO", Municipality: "4018", Kind: "solar", MW: 2.98, AsOf: day},
		// Both kinds of metering point, solar only, the row without a figure skipped.
		"0301": {Country: "NO", Municipality: "0301", Kind: "solar", MW: 54.524, AsOf: day},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		if c != want[c.Municipality] {
			t.Errorf("%s: got %+v, want %+v", c.Municipality, c, want[c.Municipality])
		}
	}
}

func TestParseElhubCapacityWithoutSolarRows(t *testing.T) {
	got, err := ParseElhubCapacity([]byte(`{"data":[{"id":"0301","attributes":{"installedCapacityPerMeteringPointTypeGroupMunicipalityDaily":[]}}]}`))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := ParseElhubCapacity([]byte(`<html>`)); err == nil {
		t.Error("an answer that is not JSON must be an error")
	}
}

// The request names the dataset, solar and a week ending now, in Norwegian time.
func TestElhubCapacityFetch(t *testing.T) {
	var asked map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
		w.Write([]byte(elhubCapacityAnswer))
	}))
	defer srv.Close()
	c := NewElhubCapacityClient()
	c.baseURL = srv.URL
	c.now = func() time.Time { return time.Date(2026, 12, 29, 20, 30, 0, 0, time.UTC) }
	got, err := c.Fetch()
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for key, want := range map[string]string{
		"dataset":         elhubCapacityDataset,
		"productionGroup": "solar",
		"startDate":       "2026-12-22T21:30:00+01:00",
		"endDate":         "2026-12-29T21:30:00+01:00",
	} {
		if len(asked[key]) != 1 || asked[key][0] != want {
			t.Errorf("%s = %v, want %s", key, asked[key], want)
		}
	}
}

func TestElhubCapacityFetchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := NewElhubCapacityClient()
	c.baseURL = srv.URL
	if _, err := c.Fetch(); err == nil {
		t.Error("HTTP 429 must be an error")
	}
}
