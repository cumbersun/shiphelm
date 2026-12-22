// Package mcpstats stores external MCP tool telemetry independently of execution.
package mcpstats

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type Call struct {
	CallID     string     `json:"call_id"`
	Started    time.Time  `json:"started_at"`
	Ended      *time.Time `json:"ended_at"`
	Duration   *int64     `json:"duration_ms"`
	User       string     `json:"user_id"`
	Credential string     `json:"credential_id"`
	Client     string     `json:"client_kind"`
	Tool       string     `json:"tool_key"`
	Outcome    string     `json:"outcome"`
	Error      string     `json:"error_code"`
	Instance   string     `json:"producer_instance"`
}

var label = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,128}$")

func validID(s string) bool { _, e := uuid.Parse(s); return e == nil }
func (c Call) Valid() bool {
	switch c.Outcome {
	case "success", "pending", "failed", "unknown":
	default:
		return false
	}
	return validID(c.CallID) && validID(c.Instance) && (c.User == "" || validID(c.User)) && (c.Credential == "" || validID(c.Credential)) && label.MatchString(c.Tool) && label.MatchString(c.Client) && (c.Error == "" || label.MatchString(c.Error)) && !c.Started.IsZero() && (c.Duration == nil || *c.Duration >= 0)
}

type Tool struct {
	Key    string `json:"key"`
	Title  string `json:"title,omitempty"`
	Domain string `json:"domain"`
	Kind   string `json:"kind"`
}
type Batch struct {
	Calls    []Call      `json:"calls"`
	Catalog  []Tool      `json:"catalog"`
	Version  string      `json:"version"`
	Coverage []Heartbeat `json:"coverage"`
}
type Heartbeat struct {
	Instance string    `json:"instance"`
	Hour     time.Time `json:"hour"`
	Expected int64     `json:"expected"`
	Dropped  int64     `json:"dropped"`
	Final    bool      `json:"final"`
}

func Ingest(db *gorm.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b Batch
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil || len(b.Calls) > 256 || len(b.Catalog) > 512 || len(b.Coverage) > 96 {
			http.Error(w, "invalid batch", 400)
			return
		}
		for _, c := range b.Calls {
			if !c.Valid() {
				http.Error(w, "invalid call", 422)
				return
			}
		}
		for _, t := range b.Catalog {
			if !label.MatchString(t.Key) || len(t.Title) > 512 || !label.MatchString(t.Domain) || (t.Kind != "read" && t.Kind != "write") || !label.MatchString(b.Version) {
				http.Error(w, "invalid catalog", 422)
				return
			}
		}
		for _, h := range b.Coverage {
			if !validID(h.Instance) || h.Hour.IsZero() || h.Expected < 0 || h.Dropped < 0 {
				http.Error(w, "invalid coverage", 422)
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		if db == nil || Save(ctx, db, b) != nil {
			http.Error(w, "statistics unavailable", 503)
			return
		}
		w.WriteHeader(204)
	}
}
func Save(ctx context.Context, db *gorm.DB, b Batch) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(b.Calls) > 0 {
			data, err := json.Marshal(b.Calls)
			if err != nil {
				return err
			}
			if err = saveCalls(tx, data, len(b.Calls)); err != nil {
				return err
			}
		}
		if len(b.Catalog) > 0 {
			raw, _ := json.Marshal(b.Catalog)
			if e := tx.Exec("SELECT pg_advisory_xact_lock(23874)").Error; e != nil {
				return e
			}
			if e := tx.Exec(`INSERT INTO mcp_stat_tool_titles(tool_key,title)
 SELECT key,title FROM jsonb_to_recordset(?::jsonb) t(key text,title text) WHERE coalesce(title,'')<>''
 ON CONFLICT(tool_key) DO UPDATE SET title=excluded.title WHERE mcp_stat_tool_titles.title<>excluded.title`, string(raw)).Error; e != nil {
				return e
			}
			if e := tx.Exec(`UPDATE mcp_stat_tool_periods p SET available_to=now() WHERE available_to IS NULL AND NOT EXISTS(SELECT 1 FROM jsonb_to_recordset(?::jsonb) t(key text,domain text,kind text) WHERE (p.tool_key,p.domain,p.access_kind)=(t.key,t.domain,t.kind))`, string(raw)).Error; e != nil {
				return e
			}
			if e := tx.Exec(`INSERT INTO mcp_stat_tool_periods(tool_key,available_from,domain,access_kind,catalog_version) SELECT key,now(),domain,kind,? FROM jsonb_to_recordset(?::jsonb) t(key text,domain text,kind text) ON CONFLICT DO NOTHING`, b.Version, string(raw)).Error; e != nil {
				return e
			}
		}
		for _, h := range b.Coverage {
			if e := tx.Exec(`INSERT INTO mcp_stat_coverage(stream,scope,hour_start,status,expected_count,stored_count,reason)
 SELECT 'calls',?,?::timestamptz,CASE WHEN ?::bigint>0 THEN 'gap' WHEN ? AND count(*)=? THEN 'complete' ELSE 'delayed' END,?,count(*),''
 FROM mcp_stat_calls WHERE producer_instance=?::uuid AND started_at>=? AND started_at<?::timestamptz+interval '1 hour'
 ON CONFLICT(stream,scope,hour_start) DO UPDATE SET status=excluded.status,expected_count=excluded.expected_count,stored_count=excluded.stored_count,checked_at=now()
 WHERE mcp_stat_coverage.expected_count<=excluded.expected_count`, h.Instance, h.Hour, h.Dropped, h.Final, h.Expected, h.Expected, h.Instance, h.Hour, h.Hour).Error; e != nil {
				return e
			}
		}
		return nil
	})
}

// Idempotent retries keep the first committed fact. Inspect duplicates only on a replay.
func saveCalls(tx *gorm.DB, data []byte, requested int) error {
	const input = `SELECT call_id,started_at,ended_at,duration_ms,nullif(user_id,'')::uuid AS user_id,nullif(credential_id,'')::uuid AS credential_id,client_kind,tool_key,outcome,error_code,producer_instance
 FROM jsonb_to_recordset(?::jsonb) x(call_id uuid,started_at timestamptz,ended_at timestamptz,duration_ms bigint,user_id text,credential_id text,client_kind text,tool_key text,outcome text,error_code text,producer_instance uuid)`
	var inserted int
	if err := tx.Raw(`WITH added AS (INSERT INTO mcp_stat_calls(call_id,started_at,ended_at,duration_ms,user_id,credential_id,client_kind,tool_key,outcome,error_code,producer_instance) `+input+`
 ORDER BY call_id ON CONFLICT DO NOTHING RETURNING user_id,started_at), updated AS (
 INSERT INTO mcp_stat_users SELECT user_id,min(started_at),max(started_at) FROM added WHERE user_id IS NOT NULL GROUP BY user_id ORDER BY user_id
 ON CONFLICT(user_id) DO UPDATE SET first_call_at=least(mcp_stat_users.first_call_at,excluded.first_call_at),last_call_at=greatest(mcp_stat_users.last_call_at,excluded.last_call_at))
 SELECT count(*) FROM added`, string(data)).Scan(&inserted).Error; err != nil || inserted == requested {
		return err
	}
	var conflicts int
	err := tx.Raw(`WITH input AS (`+input+`) SELECT count(*) FROM input i JOIN mcp_stat_calls s USING(call_id)
 WHERE (i.started_at,i.ended_at,i.duration_ms,i.user_id,i.credential_id,i.client_kind,i.tool_key,i.outcome,i.error_code,i.producer_instance)
 IS DISTINCT FROM (s.started_at,s.ended_at,s.duration_ms,s.user_id,s.credential_id,s.client_kind,s.tool_key,s.outcome,s.error_code,s.producer_instance)`, string(data)).Scan(&conflicts).Error
	if conflicts > 0 {
		logx.Errorf("MCP statistics: %d conflicting call deliveries", conflicts)
	}
	return err
}
