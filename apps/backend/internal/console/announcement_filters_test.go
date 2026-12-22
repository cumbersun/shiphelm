// @description Announcement audit filters share the existing administrator audit endpoint.
package console

import (
	"net/http/httptest"
	"testing"
)

func TestAnnouncementAuditFilter(t *testing.T) {
	f, e := parseFilters(httptest.NewRequest("GET", "/?resourceType=announcement&action=announcement.publish", nil))
	if e != nil || f.ResourceType != "announcement" {
		t.Fatal(f, e)
	}
}
