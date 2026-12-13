// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestSystemNameplateInference(t *testing.T) {
	single := []promutil.Series{
		{Name: "snmp_pdu_system_info", Labels: map[string]string{"pdu_id": "1"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1", "input_type": "single_phase", "voltage_type": "line_to_neutral", "rated_va": "2400"}, Value: 1},
		{Name: "snmp_pdu_phase_info", Labels: map[string]string{"pdu_id": "1", "inlet_id": "1", "id": "1", "rated_amps": "20"}, Value: 1},
	}
	fillSystemVAFromInlet(single)
	fillSystemFromPhases(single)
	if single[0].Labels["rated_va_min"] != "2400" || single[0].Labels["rated_voltage_min"] != "120" || single[0].Labels["rated_voltage_max"] != "120" {
		t.Fatalf("single phase line_to_neutral: %+v", single[0].Labels)
	}

	unrated := []promutil.Series{
		{Name: "snmp_pdu_system_info", Labels: map[string]string{"pdu_id": "1"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1", "rated_va": "17300"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1"}, Value: 1},
	}
	fillSystemVAFromInlet(unrated)
	if unrated[0].Labels["rated_va_min"] != "" || unrated[0].Labels["rated_va_max"] != "" {
		t.Fatalf("unrated inlet: %+v", unrated[0].Labels)
	}

	conflict := []promutil.Series{
		{Name: "snmp_pdu_system_info", Labels: map[string]string{"pdu_id": "1"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1", "rated_va": "17300"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1", "rated_va": "10000"}, Value: 1},
	}
	fillSystemVAFromInlet(conflict)
	if conflict[0].Labels["rated_va_min"] != "" || conflict[0].Labels["rated_va_max"] != "" {
		t.Fatalf("conflicting inlets: %+v", conflict[0].Labels)
	}

	partial := []promutil.Series{
		{Name: "snmp_pdu_system_info", Labels: map[string]string{"pdu_id": "1"}, Value: 1},
		{Name: "snmp_pdu_inlet_info", Labels: map[string]string{"pdu_id": "1", "input_type": "wye", "voltage_type": "line_to_neutral", "rated_va": "17300"}, Value: 1},
		{Name: "snmp_pdu_phase_info", Labels: map[string]string{"pdu_id": "1", "inlet_id": "1", "id": "1", "rated_amps": "24"}, Value: 1},
		{Name: "snmp_pdu_phase_info", Labels: map[string]string{"pdu_id": "1", "inlet_id": "1", "id": "1", "rated_amps": "24"}, Value: 1},
	}
	fillSystemFromPhases(partial)
	if partial[0].Labels["rated_amps"] != "24" || partial[0].Labels["rated_voltage_min"] != "" || partial[0].Labels["rated_voltage_max"] != "" {
		t.Fatalf("wye with one distinct phase: %+v", partial[0].Labels)
	}
}
