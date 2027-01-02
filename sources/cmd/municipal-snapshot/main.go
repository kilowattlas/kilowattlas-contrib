// Command municipal-snapshot writes every country's newest capacity per
// municipality to data/municipal_capacity/<country>.csv (see
// municipal_snapshot.go in the package above).
//
//	cd sources
//	go run ./cmd/municipal-snapshot            # every country with a fetcher
//	go run ./cmd/municipal-snapshot DK PL      # these only
//	go run ./cmd/municipal-snapshot -out DIR   # another folder
//
// Then `python tools/build.py` writes the table of the files. It ends with
// status 1 if a country's file could not be renewed; the others are written
// all the same.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/kilowattlas/kilowattlas-contrib/sources"
)

func main() {
	out := flag.String("out", "../data/municipal_capacity", "the folder of the files")
	flag.Parse()
	var only []string
	for _, code := range flag.Args() {
		only = append(only, strings.ToUpper(code))
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := false
	for _, r := range sources.SnapshotMunicipalCapacity(*out, sources.MunicipalCapacityFetchers, only) {
		switch {
		case r.Err != nil:
			failed = true
			fmt.Printf("%s: not renewed: %v\n", r.Country, r.Err)
		case r.Changed:
			fmt.Printf("%s: %d rows written\n", r.Country, r.Rows)
		default:
			fmt.Printf("%s: %d rows, unchanged\n", r.Country, r.Rows)
		}
	}
	if failed {
		os.Exit(1)
	}
}
