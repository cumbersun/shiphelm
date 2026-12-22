package productacceptance

// scope is a constant SQL predicate supplied by internal callers. Qualification
// facts live only in batch pools; latest is selected before filtering by state
// so a repaired requirement does not keep exposing an older quarantine.
func latestBatchEvaluations(scope string) string {
	return `(SELECT DISTINCT ON (c.requirement_id) c.requirement_id,c.run_id,c.facts,r.scheduled_at AS updated_at
 FROM product_acceptance_run_candidates c JOIN product_acceptance_runs r ON r.id=c.run_id ` + scope + `
 ORDER BY c.requirement_id,r.scheduled_at DESC,r.created_at DESC,r.id DESC)`
}
