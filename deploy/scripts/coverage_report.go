// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

func main() {
	dir := flag.String("dir", "deploy/normalize", "normalize pack directory")
	flag.Parse()
	c, err := normalize.LoadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load: %v\n", err)
		os.Exit(1)
	}

	vendors := make([]string, 0, len(c.Vendors))
	for v := range c.Vendors {
		vendors = append(vendors, v)
	}
	sort.Strings(vendors)

	fmt.Println("# SNMP canonical metric coverage (per device class)")
	report := c.CoverageReport()
	for _, vendor := range vendors {
		pack := c.Vendors[vendor]
		classMetrics := make([]string, 0)
		for name, class := range c.MetricClass {
			if class == pack.Class {
				classMetrics = append(classMetrics, name)
			}
		}
		sort.Strings(classMetrics)
		covered := 0
		for _, m := range classMetrics {
			if report[vendor][m] {
				covered++
			}
		}
		total := len(classMetrics)
		pct := 0.0
		if total > 0 {
			pct = float64(covered) / float64(total) * 100
		}
		fmt.Printf("%s [%s]: %d/%d (%.0f%%)\n", vendor, pack.Class, covered, total, pct)
		for _, m := range classMetrics {
			if !report[vendor][m] {
				fmt.Printf("  - missing %s\n", m)
			}
		}
	}
}
