package sources

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The shape of the answer is the example in Fingrid's OpenAPI description
// (developer-data.fingrid.fi); the service has not been run against the real
// API, which needs a key.
const fingridExamplePage1 = `{"data":[
 {"datasetId":192,"startTime":"2023-06-28T12:15:00.0000000+00:00","endTime":"2023-06-28T12:18:00.0000000+00:00","value":9186.8},
 {"datasetId":87,"startTime":"2023-06-28T12:15:00.000Z","endTime":"2023-06-28T12:18:00.000Z","value":-412},
 {"datasetId":188,"startTime":"2023-06-28T12:15:00.0000000+00:00","endTime":"2023-06-28T12:18:00.0000000+00:00","value":null}],
 "pagination":{"total":4,"lastPage":2,"prevPage":null,"nextPage":2,"perPage":3,"currentPage":1,"from":0,"to":3}}`

const fingridExamplePage2 = `{"data":[
 {"datasetId":30,"startTime":"2023-06-28T12:16:00.0000000+00:00","endTime":"2023-06-28T12:17:00.0000000+00:00","value":1500.5}],
 "pagination":{"total":4,"lastPage":2,"prevPage":1,"nextPage":null,"perPage":3,"currentPage":2,"from":3,"to":4}}`

func TestParseFingridPage(t *testing.T) {
	points, next, err := parseFingridPage([]byte(fingridExamplePage1))
	if err != nil {
		t.Fatal(err)
	}
	if next != 2 {
		t.Errorf("next page = %d, want 2", next)
	}
	// The row without a value is left out.
	if len(points) != 2 {
		t.Fatalf("got %d points, want 2", len(points))
	}
	want := time.Date(2023, 6, 28, 12, 15, 0, 0, time.UTC)
	if points[0].DatasetID != 192 || !points[0].Start.Equal(want) || points[0].Value != 9186.8 {
		t.Errorf("first point = %+v", points[0])
	}
	if points[1].DatasetID != 87 || !points[1].Start.Equal(want) || points[1].Value != -412 {
		t.Errorf("second point = %+v", points[1])
	}
}

func TestFingridFetchPagesKeyAndGap(t *testing.T) {
	var times []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		times = append(times, time.Now())
		if r.Header.Get("x-api-key") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/data" || r.URL.Query().Get("datasets") != "192,87" || r.URL.Query().Get("sortOrder") != "asc" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if r.URL.Query().Get("page") == "2" {
			w.Write([]byte(fingridExamplePage2))
			return
		}
		w.Write([]byte(fingridExamplePage1))
	}))
	defer server.Close()

	s := NewFingridClient(" secret\n")
	s.baseURL = server.URL
	s.gap = 150 * time.Millisecond
	points, err := s.Fetch([]int{192, 87}, time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 3 {
		t.Errorf("got %d points over two pages, want 3", len(points))
	}
	if len(times) != 2 {
		t.Fatalf("made %d requests, want 2", len(times))
	}
	if gap := times[1].Sub(times[0]); gap < 140*time.Millisecond {
		t.Errorf("requests %v apart, want at least the gap", gap)
	}
}

func TestFingridFetchReportsLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	s := NewFingridClient("k")
	s.baseURL = server.URL
	s.gap = 0
	if _, err := s.Fetch([]int{192}, time.Now().Add(-time.Hour), time.Now()); err == nil {
		t.Error("a 429 answer gave no error")
	}
}

func TestFingridOffWithoutKey(t *testing.T) {
	s := NewFingridClient("  ")
	if s.Enabled() {
		t.Error("enabled without a key")
	}
}

func TestFingridDatasetsAreDistinct(t *testing.T) {
	seen := map[int]bool{}
	for _, id := range FingridDatasetIDs() {
		if seen[id] {
			t.Errorf("dataset %d is listed twice", id)
		}
		seen[id] = true
	}
	if len(seen) != 14 {
		t.Errorf("%d datasets, want 14", len(seen))
	}
}
