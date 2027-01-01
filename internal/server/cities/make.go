//go:build ignore

// Makes cities.gz from GeoNames' cities5000.txt (https://download.geonames.org/export/dump/):
//
//	go run make.go cities5000.txt
package main

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
)

func main() {
	in, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	out, err := os.Create("cities.gz")
	if err != nil {
		log.Fatal(err)
	}
	z, _ := gzip.NewWriterLevel(out, gzip.BestCompression)
	s := bufio.NewScanner(in)
	s.Buffer(nil, 1<<20)
	n := 0
	for s.Scan() {
		f := strings.Split(s.Text(), "\t")
		// Not parts of a city, or places that are gone.
		if len(f) < 18 || slices.Contains([]string{"PPLX", "PPLH", "PPLQ", "PPLW"}, f[7]) {
			continue
		}
		lat, _ := strconv.ParseFloat(f[4], 64)
		lon, _ := strconv.ParseFloat(f[5], 64)
		people, _ := strconv.Atoi(f[14])
		in, plain := f[8], ""
		if in == "US" {
			in += "-" + f[10]
		}
		if f[2] != f[1] {
			plain = f[2]
		}
		fmt.Fprintf(z, "%s\t%.2f\t%.2f\t%d\t%s\t%s\t%s\n", f[1], lat, lon, people/1000, in, f[17], plain)
		n++
	}
	if err := s.Err(); err != nil {
		log.Fatal(err)
	}
	if err := z.Close(); err != nil {
		log.Fatal(err)
	}
	if err := out.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Println(n, "places")
}
