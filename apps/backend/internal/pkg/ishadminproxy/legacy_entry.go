package ishadminproxy

import (
	"net/http"
	"net/url"
)

// RedirectLegacyEntry serves no management data. Console performs live SSO and
// module authorization at the destination; all ISH API routes keep their guards.
func RedirectLegacyEntry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet || r.URL.RawPath != "" || (r.URL.Path != Prefix && r.URL.Path != Prefix+"/") {
		http.NotFound(w, r)
		return
	}
	target := "/console/harness"
	if r.URL.RawQuery != "" {
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(query) != 1 || len(query["spaceId"]) != 1 || !entrySpaceID.MatchString(query.Get("spaceId")) {
			http.NotFound(w, r)
			return
		}
		target += "?" + url.Values{"spaceId": {query.Get("spaceId")}}.Encode()
	}
	// A 302 without a fragment preserves the bookmark's fragment in the browser.
	// Console translates the fixed legacy panel names to its canonical routes.
	http.Redirect(w, r, target, http.StatusFound)
}
