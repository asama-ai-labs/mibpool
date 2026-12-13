// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package discover

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gosnmp/gosnmp"
	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

const sysObjectIDOID = "1.3.6.1.2.1.1.2.0"

type Result struct {
	VendorID    string
	SysObjectID string
	Identity    normalize.Identity
}

type Resolver struct {
	catalog *normalize.Catalog
	mu      sync.RWMutex
	cache   map[string]Result
}

func NewResolver(catalog *normalize.Catalog) *Resolver {
	return &Resolver{
		catalog: catalog,
		cache:   map[string]Result{},
	}
}

func (r *Resolver) Resolve(ctx context.Context, target, authName string, auth *config.Auth, vendorOverride string) (Result, error) {
	key := cacheKey(target, authName, vendorOverride)
	r.mu.RLock()
	if res, ok := r.cache[key]; ok {
		r.mu.RUnlock()
		return res, nil
	}
	r.mu.RUnlock()

	res, err := r.probe(ctx, target, auth, vendorOverride)
	if err != nil {
		return Result{}, err
	}

	r.mu.Lock()
	r.cache[key] = res
	r.mu.Unlock()
	return res, nil
}

func cacheKey(target, authName, vendorOverride string) string {
	return target + "|" + authName + "|" + vendorOverride
}

func (r *Resolver) probe(ctx context.Context, target string, auth *config.Auth, vendorOverride string) (Result, error) {
	g, cleanup, err := newClient(ctx, target, auth)
	if err != nil {
		return Result{}, err
	}
	defer cleanup()

	vendorID := vendorOverride
	sysObjectID := ""
	if vendorID == "" {
		oid, err := snmpGetString(g, sysObjectIDOID)
		if err != nil {
			return Result{}, fmt.Errorf("read sysObjectID: %w", err)
		}
		sysObjectID = oid
		vendorID, err = r.pickVendor(g, sysObjectID)
		if err != nil {
			return Result{}, err
		}
	}

	pack, ok := r.catalog.Vendors[vendorID]
	if !ok {
		return Result{}, fmt.Errorf("unknown vendor %q", vendorID)
	}

	identity, err := probeIdentity(g, pack.Profile.Identity)
	if err != nil {
		return Result{}, err
	}

	return Result{
		VendorID:    vendorID,
		SysObjectID: sysObjectID,
		Identity:    identity,
	}, nil
}

// pickVendor returns the first candidate pack for sysObjectID whose
// requires_oid answers (packs without one always qualify).
func (r *Resolver) pickVendor(g *gosnmp.GoSNMP, sysObjectID string) (string, error) {
	cands := r.catalog.VendorCandidates(sysObjectID)
	for _, id := range cands {
		need := strings.TrimPrefix(strings.TrimSpace(r.catalog.Vendors[id].Profile.RequiresOID), ".")
		if need == "" {
			return id, nil
		}
		ok, err := hasSubtree(g, need)
		if err != nil {
			return "", fmt.Errorf("probe %s for %s: %w", need, id, err)
		}
		if ok {
			return id, nil
		}
	}
	if len(cands) == 0 {
		return "", fmt.Errorf("unsupported sysObjectID %q", sysObjectID)
	}
	return "", fmt.Errorf("unsupported sysObjectID %q: no candidate pack (%s) answered its requires_oid", sysObjectID, strings.Join(cands, ", "))
}

// hasSubtree reports whether the agent holds any value at or under oid.
func hasSubtree(g *gosnmp.GoSNMP, oid string) (bool, error) {
	res, err := g.GetNext([]string{oid})
	if err != nil {
		return false, err
	}
	if len(res.Variables) != 1 {
		return false, nil
	}
	v := res.Variables[0]
	switch v.Type {
	case gosnmp.EndOfMibView, gosnmp.NoSuchObject, gosnmp.NoSuchInstance:
		return false, nil
	}
	name := strings.TrimPrefix(v.Name, ".")
	return name == oid || strings.HasPrefix(name, oid+"."), nil
}

func newClient(ctx context.Context, target string, auth *config.Auth) (*gosnmp.GoSNMP, func(), error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		host = target
		portStr = "161"
	}
	port, err := net.LookupPort("udp", portStr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid port %q: %w", portStr, err)
	}

	g := &gosnmp.GoSNMP{
		Target:  host,
		Port:    uint16(port),
		Timeout: 5 * time.Second,
		Retries: 1,
		MaxOids: gosnmp.MaxOids,
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining > 0 && remaining < g.Timeout {
			g.Timeout = remaining
		}
	}
	auth.ConfigureSNMP(g, "")

	if err := g.Connect(); err != nil {
		return nil, nil, fmt.Errorf("snmp connect: %w", err)
	}
	return g, func() { _ = g.Conn.Close() }, nil
}

func probeIdentity(g *gosnmp.GoSNMP, ids normalize.ProfileIdentity) (normalize.Identity, error) {
	oidToField := map[string]*string{}
	var oids []string
	if ids.ProductNameOID != "" {
		oidToField[ids.ProductNameOID] = new(string)
		oids = append(oids, ids.ProductNameOID)
	}
	if ids.MachineTypeOID != "" {
		oidToField[ids.MachineTypeOID] = new(string)
		oids = append(oids, ids.MachineTypeOID)
	}
	if ids.SerialNumberOID != "" {
		oidToField[ids.SerialNumberOID] = new(string)
		oids = append(oids, ids.SerialNumberOID)
	}
	if len(oids) == 0 {
		return normalize.Identity{}, nil
	}

	result, err := g.Get(oids)
	if err != nil {
		return normalize.Identity{}, fmt.Errorf("read identity oids: %w", err)
	}
	for _, pdu := range result.Variables {
		name := strings.TrimPrefix(pdu.Name, ".")
		field, ok := oidToField[name]
		if !ok {
			continue
		}
		val, err := pduAsString(&pdu)
		if err != nil {
			return normalize.Identity{}, fmt.Errorf("parse %s: %w", name, err)
		}
		*field = val
	}

	id := normalize.Identity{}
	if ids.ProductNameOID != "" {
		id.ProductName = *oidToField[ids.ProductNameOID]
	}
	if ids.MachineTypeOID != "" {
		id.MachineType = *oidToField[ids.MachineTypeOID]
	}
	if ids.SerialNumberOID != "" {
		id.SerialNumber = *oidToField[ids.SerialNumberOID]
	}
	return id, nil
}

func snmpGetString(g *gosnmp.GoSNMP, oid string) (string, error) {
	result, err := g.Get([]string{oid})
	if err != nil {
		return "", err
	}
	if len(result.Variables) != 1 {
		return "", fmt.Errorf("expected 1 varbind for %s, got %d", oid, len(result.Variables))
	}
	return pduAsString(&result.Variables[0])
}

func pduAsString(pdu *gosnmp.SnmpPDU) (string, error) {
	if pdu.Value == nil {
		return "", nil
	}
	switch v := pdu.Value.(type) {
	case string:
		if pdu.Type == gosnmp.ObjectIdentifier {
			return strings.TrimPrefix(v, "."), nil
		}
		return v, nil
	case []byte:
		return string(v), nil
	default:
		return "", fmt.Errorf("unsupported pdu type %T for %s", pdu.Value, pdu.Name)
	}
}

func MergeIdentity(probed, scraped normalize.Identity) normalize.Identity {
	out := probed
	if scraped.ProductName != "" {
		out.ProductName = scraped.ProductName
	}
	if scraped.MachineType != "" {
		out.MachineType = scraped.MachineType
	}
	if scraped.SerialNumber != "" {
		out.SerialNumber = scraped.SerialNumber
	}
	return out
}
