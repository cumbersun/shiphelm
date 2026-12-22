package repo

import (
	"context"
	"encoding/json"
	"fmt"
)

// ExtractionCheckpoint binds a validated proposal to the full model input and
// exact run scope. nil proposal reads only. First writer wins; its canonical
// stored value is returned so concurrent reviews cannot diverge. It changes no
// run receipt or attempt counter and grants no delivery permission.
func (r *AbeeTodoRunRepository) ExtractionCheckpoint(ctx context.Context, id, env, app, evidence, manifest string, proposal []byte) ([]byte, error) {
	if r == nil || r.db == nil || id == "" || env == "" || app == "" || !abeeTodoDigestPattern.MatchString(evidence) || !abeeTodoDigestPattern.MatchString(manifest) {
		return nil, fmt.Errorf("checkpoint requires exact frozen run and input digests")
	}
	if proposal != nil {
		var object map[string]json.RawMessage
		if json.Unmarshal(proposal, &object) != nil || len(object) == 0 {
			return nil, fmt.Errorf("checkpoint requires a validated typed object")
		}
	}
	const scope = `SELECT * FROM lark_abee_group_todo_runs WHERE id=?::uuid AND environment=? AND app_id=? AND evidence_digest=? AND review_disposition IS NULL AND submitted_at IS NULL AND inference_attempt_count>0`
	var rows []struct{ Extraction *string }
	var err error
	if proposal == nil {
		err = r.db.WithContext(ctx).Raw(`WITH u AS (`+scope+`) SELECT c.extraction::text AS extraction FROM u LEFT JOIN lark_abee_todo_extraction_checkpoints c
 ON c.environment=u.environment AND c.app_id=u.app_id AND c.chat_id=u.chat_id AND c.membership_generation=u.membership_generation
 AND c.run_kind=u.run_kind AND c.debug_run_id=u.debug_run_id AND c.contract_digest=u.contract_digest AND c.manifest_digest=?`, id, env, app, evidence, manifest).Scan(&rows).Error
	} else {
		err = r.db.WithContext(ctx).Raw(`WITH u AS (`+scope+`)
 INSERT INTO lark_abee_todo_extraction_checkpoints AS c(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,contract_digest,manifest_digest,original_run_id,extraction)
 SELECT environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,contract_digest,?,id,?::jsonb FROM u
 ON CONFLICT(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,contract_digest,manifest_digest)
 DO UPDATE SET extraction=c.extraction RETURNING extraction::text`, id, env, app, evidence, manifest, string(proposal)).Scan(&rows).Error
	}
	if err != nil {
		return nil, fmt.Errorf("checkpoint storage unavailable: %w", err)
	}
	if len(rows) != 1 {
		return nil, fmt.Errorf("checkpoint run is terminal or outside exact frozen scope")
	}
	if rows[0].Extraction == nil {
		return nil, nil
	}
	return []byte(*rows[0].Extraction), nil
}
