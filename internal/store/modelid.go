package store

import (
	"context"
	"math"
)

// FillModelIDs works out model_id for requests stored without it: those
// stored before the column existed, and those that arrived before notus-swap
// had read llama-swap's model list. aliases maps each alias in llama-swap's
// config now to its model's ID. It returns how many requests it filled in.
//
// A name that isn't an alias now is kept as it is: it is a model's ID, or a
// name llama-swap doesn't know. An alias may have named another model back
// then, so its model is found from the models loaded or loading while the
// request ran (model_events), in this order:
//  1. the only such model;
//  2. the model that answered other requests with the same command
//     (cmd_hash), if it was one of them or none was found;
//  3. the alias's model now, if it was one of them;
//  4. of several, the one that started loading last;
//  5. with none, the alias's model now.
func (s *Store) FillModelIDs(ctx context.Context, aliases map[string]string) (int, error) {
	type req struct {
		id         int64
		model, cmd string
		start, end int64
	}
	var reqs []req
	rows, err := s.db.QueryContext(ctx, `SELECT id, model, COALESCE(cmd_hash, ''), started_at, COALESCE(finished_at, started_at)
		FROM requests WHERE model_id IS NULL ORDER BY id`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var r req
		if err := rows.Scan(&r.id, &r.model, &r.cmd, &r.start, &r.end); err != nil {
			rows.Close()
			return 0, err
		}
		reqs = append(reqs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(reqs) == 0 {
		return 0, err
	}

	loaded, err := s.loadedSpans(ctx)
	if err != nil {
		return 0, err
	}
	// The models each command answered for. A command used by two models
	// says nothing.
	cmdModels := map[string]map[string]bool{}
	addCmd := func(cmd, model string) {
		if cmd == "" || model == "" {
			return
		}
		if cmdModels[cmd] == nil {
			cmdModels[cmd] = map[string]bool{}
		}
		cmdModels[cmd][model] = true
	}
	rows, err = s.db.QueryContext(ctx, `SELECT DISTINCT cmd_hash, model_id FROM requests WHERE cmd_hash IS NOT NULL AND model_id IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var cmd, model string
		if err := rows.Scan(&cmd, &model); err != nil {
			rows.Close()
			return 0, err
		}
		addCmd(cmd, model)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	ids := make([]string, len(reqs))
	cands := make([][]span, len(reqs))
	for i, r := range reqs {
		now, alias := aliases[r.model]
		if !alias {
			ids[i] = r.model
			continue
		}
		for _, sp := range loaded {
			if sp.from <= r.end && sp.to >= r.start {
				cands[i] = append(cands[i], sp)
			}
		}
		switch {
		case len(cands[i]) == 1:
			ids[i] = cands[i][0].model
		case len(cands[i]) == 0 && r.cmd == "":
			ids[i] = now
		}
		addCmd(r.cmd, ids[i])
	}
	for i, r := range reqs {
		if ids[i] != "" || r.model == "" {
			continue
		}
		if m := cmdModels[r.cmd]; len(m) == 1 {
			for model := range m {
				if len(cands[i]) == 0 || hasModel(cands[i], model) {
					ids[i] = model
				}
			}
		}
		if ids[i] != "" {
			continue
		}
		now := aliases[r.model]
		if len(cands[i]) == 0 || hasModel(cands[i], now) {
			ids[i] = now
			continue
		}
		last := cands[i][0]
		for _, sp := range cands[i][1:] {
			if sp.from > last.from {
				last = sp
			}
		}
		ids[i] = last.model
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	filled := 0
	for i, r := range reqs {
		res, err := tx.ExecContext(ctx, `UPDATE requests SET model_id = ? WHERE id = ? AND model_id IS NULL`, ids[i], r.id)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		filled += int(n)
	}
	return filled, tx.Commit()
}

// span is a time a model was loading or loaded, in unix ms. to is MaxInt64
// while it still is.
type span struct {
	model    string
	from, to int64
}

func hasModel(spans []span, model string) bool {
	for _, sp := range spans {
		if sp.model == model {
			return true
		}
	}
	return false
}

// loadedSpans reads model_events into the times each model was starting or
// ready.
func (s *Store) loadedSpans(ctx context.Context) ([]span, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, model, to_state FROM model_events ORDER BY at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []span
	open := map[string]int{} // model -> index in out of its open span
	for rows.Next() {
		var at int64
		var model, to string
		if err := rows.Scan(&at, &model, &to); err != nil {
			return nil, err
		}
		i, isOpen := open[model]
		active := to == "starting" || to == "ready"
		switch {
		case active && !isOpen:
			open[model] = len(out)
			out = append(out, span{model: model, from: at, to: math.MaxInt64})
		case !active && isOpen:
			out[i].to = at
			delete(open, model)
		}
	}
	return out, rows.Err()
}
