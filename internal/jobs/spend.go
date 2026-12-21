package jobs

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"
)

// Spend is what the steps of a team's runs spent (IMP-195): the cost in
// USD, the tokens, and how many steps spent something.
type Spend struct {
	CostUSD float64 `json:"cost_usd"`
	Tokens  int64   `json:"tokens"`
	Steps   int     `json:"steps"`
}

// TeamSpend sums what the steps of the runs of team in project spent,
// those that finished at since or later (IMP-195): the start of the day,
// for a daily budget. A run that ended before since has no such step.
func (s *Store) TeamSpend(project, team string, since time.Time) (Spend, error) {
	var sp Spend
	if team == "" {
		return sp, nil
	}
	// team != '' lets the query read the partial index runs_team.
	err := s.db.QueryRow(`SELECT COALESCE(SUM(s.cost_usd), 0), COALESCE(SUM(s.tokens), 0), COUNT(*)
		FROM runs r JOIN steps s ON s.run_id = r.id
		WHERE r.project = ? AND r.team = ? AND r.team != '' AND (r.finished = 0 OR r.finished >= ?)
		AND s.finished >= ? AND (s.cost_usd > 0 OR s.tokens > 0)`,
		project, team, ms(since), ms(since)).Scan(&sp.CostUSD, &sp.Tokens, &sp.Steps)
	return sp, err
}

// TeamSpendByTask is TeamSpend by the task each run executed (IMP-233): the
// office's map sums a role's from its tasks. A run with no task, as a
// coordinator's without one, counts under "".
func (s *Store) TeamSpendByTask(project, team string, since time.Time) (map[string]Spend, error) {
	out := map[string]Spend{}
	if team == "" {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT r.task, COALESCE(SUM(s.cost_usd), 0), COALESCE(SUM(s.tokens), 0), COUNT(*)
		FROM runs r JOIN steps s ON s.run_id = r.id
		WHERE r.project = ? AND r.team = ? AND r.team != '' AND (r.finished = 0 OR r.finished >= ?)
		AND s.finished >= ? AND (s.cost_usd > 0 OR s.tokens > 0)
		GROUP BY r.task`,
		project, team, ms(since), ms(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var task string
		var sp Spend
		if err := rows.Scan(&task, &sp.CostUSD, &sp.Tokens, &sp.Steps); err != nil {
			return nil, err
		}
		out[task] = sp
	}
	return out, rows.Err()
}

// CostOf reads what a step spent from its output (IMP-195): the cost in
// USD and the usage.total_tokens of a JSON object, as the agent-run/1
// contract writes them. Anything else reads 0: another output, a value
// missing, not a number, or below 0.
func CostOf(output []byte) (costUSD float64, tokens int64) {
	output = bytes.TrimLeft(output, " \t\r\n")
	if len(output) == 0 || output[0] != '{' ||
		!bytes.Contains(output, []byte(`"cost"`)) && !bytes.Contains(output, []byte(`"total_tokens"`)) {
		return 0, 0
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(output, &top) != nil {
		return 0, 0
	}
	costUSD, _ = amount(top["cost"])
	var usage map[string]json.RawMessage
	if u := top["usage"]; len(u) > 0 && u[0] == '{' && json.Unmarshal(u, &usage) == nil {
		if n, ok := amount(usage["total_tokens"]); ok && n < math.MaxInt64 {
			tokens = int64(n)
		}
	}
	return costUSD, tokens
}

// amount reads a JSON number, finite and at least 0.
func amount(raw json.RawMessage) (float64, bool) {
	var f float64
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return f, true
}

// IdemSpend sums what the steps of the runs whose idempotency key starts
// with prefix spent, those that finished at since or later: the runs of a
// discussion (IMP-265), for its budget of the day.
func (s *Store) IdemSpend(prefix string, since time.Time) (Spend, error) {
	var sp Spend
	if prefix == "" {
		return sp, nil
	}
	// The range on idem_key reads the index runs_idem_key.
	err := s.db.QueryRow(`SELECT COALESCE(SUM(s.cost_usd), 0), COALESCE(SUM(s.tokens), 0), COUNT(*)
		FROM runs r JOIN steps s ON s.run_id = r.id
		WHERE r.idem_key >= ? AND r.idem_key < ? AND (r.finished = 0 OR r.finished >= ?)
		AND s.finished >= ? AND (s.cost_usd > 0 OR s.tokens > 0)`,
		prefix, prefix+"\xff", ms(since), ms(since)).Scan(&sp.CostUSD, &sp.Tokens, &sp.Steps)
	return sp, err
}

// LastIdemSession is the session the newest step of the runs whose
// idempotency key starts with prefix kept (its output's session, as
// agent-run/1 gives it, with kept true), "" for none: the session of a
// role's last answer in a discussion, which its next one resumes.
func (s *Store) LastIdemSession(prefix string) (string, error) {
	if prefix == "" {
		return "", nil
	}
	var id sql.NullString
	err := s.db.QueryRow(`SELECT json_extract(s.output, '$.session.id')
		FROM runs r JOIN steps s ON s.run_id = r.id
		WHERE r.idem_key >= ? AND r.idem_key < ? AND s.status = ?
		AND CASE WHEN json_valid(s.output) THEN json_extract(s.output, '$.session.kept') = 1 ELSE 0 END
		ORDER BY s.finished DESC LIMIT 1`,
		prefix, prefix+"\xff", string(Done)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id.String, err
}

// LastIdem is when the newest run whose idempotency key starts with prefix
// was created, zero for none: the last time a discussion woke a role.
func (s *Store) LastIdem(prefix string) (time.Time, error) {
	var created int64
	err := s.db.QueryRow(`SELECT COALESCE(MAX(created), 0) FROM runs WHERE idem_key >= ? AND idem_key < ?`,
		prefix, prefix+"\xff").Scan(&created)
	if err != nil || created == 0 {
		return time.Time{}, err
	}
	return fromMS(created), nil
}
