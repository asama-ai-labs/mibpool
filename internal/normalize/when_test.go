// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestWhenMatchLabelNotEquals(t *testing.T) {
	w := &When{Label: "sensorType", NotEquals: "0"}
	if whenMatch(w, labelSeries("sensorType", "0"), rawIndex{}) {
		t.Fatal("label value equal to not_equals matched")
	}
	if !whenMatch(w, labelSeries("sensorType", "1"), rawIndex{}) {
		t.Fatal("label value other than not_equals did not match")
	}
	eq := &When{Label: "sensorType", Equals: "1"}
	if !whenMatch(eq, labelSeries("sensorType", "1"), rawIndex{}) {
		t.Fatal("equals no longer matches")
	}
	if whenMatch(eq, labelSeries("sensorType", "0"), rawIndex{}) {
		t.Fatal("equals matched a different value")
	}
	contains := &When{Label: "sensorType", Contains: "1"}
	if !whenMatch(contains, labelSeries("sensorType", "15"), rawIndex{}) {
		t.Fatal("contains no longer matches")
	}
}

func labelSeries(label, value string) promutil.Series {
	return promutil.Series{Labels: map[string]string{label: value}}
}
