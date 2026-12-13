// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

func TestHPEDriveFailurePredicted(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.raw.prom")
	for _, s := range raw {
		if s.Name == "cpqDaPhyDrvSmartStatus" {
			t.Logf("raw SmartStatus labels=%v val=%v", s.Labels, s.Value)
		}
	}
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ProLiant DL380 Gen10"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(out, "snmp_server_drive_failure_predicted") == 0 {
		t.Fatal("missing snmp_server_drive_failure_predicted")
	}
	for _, s := range out {
		if s.Name == "snmp_server_drive_failure_predicted" {
			t.Logf("got labels=%v val=%v", s.Labels, s.Value)
		}
	}
}
