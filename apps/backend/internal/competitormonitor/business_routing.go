package competitormonitor

import "encoding/json"

// Deployment bindings determine recipients; no Agent field can select a chat.
func (m Monitor) routeForTaxonomy(key string) (BusinessRoute, bool) {
	for _, route := range m.BusinessRoutes {
		for _, candidate := range route.TaxonomyKeys {
			if candidate == key {
				return route, true
			}
		}
	}
	return BusinessRoute{}, false
}

func (m Monitor) itemDestination(item Item) (business, chat string) {
	if item.Taxonomy != nil {
		if route, ok := m.routeForTaxonomy(*item.Taxonomy); ok {
			return route.BusinessID, route.ChatID
		}
		if route, ok := m.fallbackForTaxonomy(*item.Taxonomy); ok {
			return "fallback:" + *item.Taxonomy, route.ChatID
		}
	}
	return "", ""
}

func (job Delivery) itemIDs() []string {
	var ids []string
	if json.Unmarshal([]byte(job.ItemIDs), &ids) != nil {
		return nil
	}
	return ids
}

// Resolve the frozen delivery items and reject stale or mixed-business destinations.
func deliveryItems(m Monitor, r Report, job Delivery, ids []string) (string, []Item) {
	if len(ids) == 0 || !m.Enabled || (r.RouteSnapshot != nil && r.RouteSnapshot.SpaceID != m.SpaceID) {
		return "", nil
	}
	items := selectItems(r, ids)
	if len(items) != len(ids) {
		return "", nil
	}
	business := ""
	for _, item := range items {
		id, chat := m.itemDestination(item)
		if id == "" || chat == "" || chat != job.ChatID || (business != "" && business != id) {
			return "", nil
		}
		business = id
	}
	return business, items
}

// Summary text, unknowns, Owner lookups and split counts may only use items in
// the destination business. The stored report and its document remain unchanged.
func businessReport(m Monitor, r Report, business string) Report {
	items := []Item{}
	for _, item := range r.Items {
		id, _ := m.itemDestination(item)
		if id == business {
			items = append(items, item)
		}
	}
	r.Items = items
	return r
}
