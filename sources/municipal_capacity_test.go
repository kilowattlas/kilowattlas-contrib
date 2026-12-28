package sources

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A country file's `municipal_capacity` and the list of fetchers say the same
// thing: every name in a file is the fetcher listed for that country, and
// every fetcher listed is named in its country's file.
func TestCountryFilesAndMunicipalCapacityFetchersAgree(t *testing.T) {
	files, err := filepath.Glob("../countries/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no country files found: %v", err)
	}
	key := regexp.MustCompile(`(?m)^municipal_capacity:\s*"?([a-z0-9_]+)"?\s*$`)
	named := map[string]string{}
	for _, path := range files {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if m := key.FindSubmatch(text); m != nil {
			code := strings.ToUpper(strings.TrimSuffix(filepath.Base(path), ".yaml"))
			named[code] = string(m[1])
		}
	}
	for code, name := range named {
		if f, ok := MunicipalCapacityFetchers[code]; !ok || f.Name != name {
			t.Errorf("countries/%s.yaml names %q, MunicipalCapacityFetchers has %q", strings.ToLower(code), name, f.Name)
		}
	}
	for code, f := range MunicipalCapacityFetchers {
		if f.Fetch == nil {
			t.Errorf("%s: no Fetch", code)
		}
		if named[code] == "" {
			t.Errorf("%s has the fetcher %q, but countries/%s.yaml has no municipal_capacity", code, f.Name, strings.ToLower(code))
		}
	}
}
