package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/wispborne/notus-swap/internal/source"
)

// History is one compact entry per request of a model, for the model's page.
// The browser groups the entries into days itself.
type History struct {
	// Builds lists each server build and command the model's requests ran
	// on, in order of first use. HistoryEntry.B is an index into it.
	Builds   []HistoryBuild `json:"builds"`
	Requests []HistoryEntry `json:"requests"` // oldest first
}

// HistoryBuild is one server build and command.
type HistoryBuild struct {
	Build   string `json:"build"`    // empty when not known
	CmdHash string `json:"cmd_hash"` // empty when not known
}

// HistoryEntry is one finished, failed or cancelled request.
type HistoryEntry struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"` // when it started, unix ms
	State  string `json:"state"`
	B      int    `json:"b"`                // its build and command, as an index into History.Builds
	Client string `json:"client"`           // short name of the client (source.Name); "" when it named none
	Prompt *int64 `json:"prompt,omitempty"` // prompt tokens, cached ones included
	Cached int64  `json:"cached"`
	Output *int64 `json:"output,omitempty"`
	// Each speed in tokens per second, only when the request counts toward
	// it under the speed filter.
	Gen      *float64 `json:"gen,omitempty"`
	PromptPS *float64 `json:"prompt_ps,omitempty"`
	EnergyJ  *float64 `json:"energy_j,omitempty"`
	// Issues lists the kinds of warning found in the request, leaving out
	// muted ones and info-level issues.
	Issues []string `json:"issues,omitempty"`
}

// ModelHistory lists a model's finished, failed and cancelled requests that
// started at or after since (unix ms; 0 for all), oldest first. names are the
// model's ID and aliases; see ListOptions.Models. Speeds follow the same
// rules as ModelBuilds, and only finished requests count toward them.
func (s *Store) ModelHistory(ctx context.Context, names []string, since int64, f SpeedFilter, mutes []IssueMute) (History, error) {
	m, err := json.Marshal(mutes)
	if err != nil {
		return History{}, err
	}
	if mutes == nil {
		m = []byte("[]")
	}
	in, args := inList(names)
	rows, err := s.db.QueryContext(ctx, `SELECT `+speedColumns+`, state, energy_j,
		(SELECT group_concat(i.kind) FROM request_issues i WHERE i.request_id = r.id AND i.level = 'warning' AND `+unmuted+`)
		FROM requests r WHERE COALESCE(model_id, model) IN `+in+` AND state IN (?, ?, ?) AND started_at >= ?
		ORDER BY started_at, id`,
		append(append([]any{string(m)}, args...), StateDone, StateFailed, StateCancelled, since)...)
	if err != nil {
		return History{}, err
	}
	defer rows.Close()
	out := History{Builds: []HistoryBuild{}, Requests: []HistoryEntry{}}
	at := map[HistoryBuild]int{}
	for rows.Next() {
		var r speedRow
		var ua string
		var retry bool
		var hit, pcie *float64
		var e HistoryEntry
		var issues sql.NullString
		if err := rows.Scan(&r.id, &r.started, &r.build, &r.cmd, &r.prompt, &r.cached, &r.output, &r.promptPS, &r.genPS,
			&r.workMs, &r.overlapMs, &ua, &retry, &r.images, &r.structured, &hit, &pcie,
			&e.State, &e.EnergyJ, &issues); err != nil {
			return History{}, err
		}
		r.client = source.Name(ua, retry)
		k := HistoryBuild{r.build, r.cmd}
		b, ok := at[k]
		if !ok {
			b = len(out.Builds)
			at[k] = b
			out.Builds = append(out.Builds, k)
		}
		e.ID, e.At, e.B, e.Client, e.Cached = r.id, r.started, b, r.client, r.cached
		if r.prompt >= 0 {
			e.Prompt = &r.prompt
		}
		if r.output >= 0 {
			e.Output = &r.output
		}
		if e.State == StateDone {
			if f.countsGen(r) {
				e.Gen = r.genPS
			}
			if f.countsPrompt(r) {
				e.PromptPS = r.promptPS
			}
		}
		if issues.Valid && issues.String != "" {
			e.Issues = strings.Split(issues.String, ",")
		}
		out.Requests = append(out.Requests, e)
	}
	return out, rows.Err()
}
