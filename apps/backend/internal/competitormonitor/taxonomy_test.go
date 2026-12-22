package competitormonitor

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func TestAllMapping131TaxonomiesReachDecodeAndExplicitRoute(t *testing.T) {
	m := testMonitor()
	m.MappingVersion = "1.3.1"
	var report Report
	if err := json.Unmarshal(fixture(t, "route-snapshot-report.json"), &report); err != nil {
		t.Fatal(err)
	}
	report.MappingVersion = m.MappingVersion
	keys := make([]string, 0, len(taxonomy))
	for key := range taxonomy {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if len(keys) != 44 {
		t.Fatalf("mapping 1.3.1 has 44 supported classifications, got %d", len(keys))
	}
	seed := report.Items[0]
	report.Items = nil
	report.RouteSnapshot.BusinessRoutes = nil
	for i, key := range keys {
		item := seed
		item.ID = fmt.Sprintf("item-%d", i)
		item.Taxonomy = &key
		report.Items = append(report.Items, item)
		report.RouteSnapshot.BusinessRoutes = append(report.RouteSnapshot.BusinessRoutes, SnapshotRoute{
			BusinessID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i), ChatID: "oc_test", TaxonomyKeys: []string{key},
		})
	}
	for _, routeCount := range []int{len(keys), 1} {
		if routeCount == 1 {
			report.RouteSnapshot.BusinessRoutes = report.RouteSnapshot.BusinessRoutes[:1]
			report.RouteSnapshot.BusinessRoutes[0].TaxonomyKeys = keys
		}
		raw, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := Decode(raw, m)
		if err != nil {
			t.Fatalf("%d routes: %v", routeCount, err)
		}
		routed := reportMonitor(m, decoded)
		for _, item := range decoded.Items {
			if _, ok := routed.routeForTaxonomy(*item.Taxonomy); !ok {
				t.Errorf("unrouted classification %q", *item.Taxonomy)
			}
		}
	}
}
