package llamaswap

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Strata is what a Strata server reports on its /metrics, in JSON: its
// engine's settings and its own record of each recent request.
type Strata struct {
	// Engine is the settings the engine runs with, such as "kv": "int8".
	Engine map[string]any
	// Requests is the newest finished requests, newest first. Strata keeps
	// the last 12 in /metrics.
	Requests []StrataRequest
	// Cache is the prompt cache now: each slot, and the conversations kept
	// in RAM. Nil when Strata didn't report it.
	Cache *StrataCache
}

// StrataCache is what Strata keeps of earlier prompts, for the model
// detail. Each slot keeps the last conversation it ran, so the next turn of
// that conversation only reads its new tokens. The conversation cache keeps
// more of them in RAM ("parked") and puts one back into a slot when its
// conversation continues.
type StrataCache struct {
	Slots []StrataSlot `json:"slots"`
	// Conversations is nil when the engine reported no conversation cache.
	Conversations *StrataConversations `json:"conversations,omitempty"`
	// Totals since the engine started.
	Totals *StrataTotals `json:"totals,omitempty"`
}

// StrataSlot is one of Strata's slots, from live.slots in its /metrics.
type StrataSlot struct {
	Slot int `json:"slot"`
	// State is "idle", "reading" (the prompt) or "generating".
	State string `json:"state"`
	// HeldTokens is the tokens an idle slot keeps for its conversation's
	// next turn.
	HeldTokens *int64 `json:"held_tokens,omitempty"`
	// PromptTokens, PromptRead and Generated describe the request a busy
	// slot runs. PromptRead is only sent while it reads.
	PromptTokens *int64 `json:"prompt_tokens,omitempty"`
	PromptRead   *int64 `json:"prompt_read,omitempty"`
	Generated    *int64 `json:"generated,omitempty"`
}

// StrataConversations is Strata's conversation cache, from
// conversation_cache in its /metrics. Strata counts the events from its
// engine's log since the engine started.
type StrataConversations struct {
	Enabled   bool   `json:"enabled"`
	BudgetMiB *int64 `json:"budget_mib"`
	// MaxParked is how many conversations it keeps at most.
	MaxParked *int64 `json:"max_parked"`
	// MinTokens is the shortest conversation it keeps.
	MinTokens *int64 `json:"min_tokens,omitempty"`
	// Parked and Bytes are from the engine's last park or put-back.
	Parked int64 `json:"parked"`
	Bytes  int64 `json:"bytes"`
	// Parks, Restores and Evictions count conversations kept, put back into
	// a slot, and dropped to make room.
	Parks     int64 `json:"parks"`
	Restores  int64 `json:"restores"`
	Evictions int64 `json:"evictions"`
	// Refused counts conversations not kept, by Strata's reason: "short",
	// "budget", "ram_floor" and others.
	Refused map[string]int64 `json:"refused"`
	// LastEvent is "parked", "restored" or "restored from disk", for
	// LastTokens tokens at LastAt (unix seconds).
	LastEvent  *string  `json:"last_event"`
	LastTokens *int64   `json:"last_tokens"`
	LastAt     *float64 `json:"last_at"`
	// The disk layer, when it is on.
	DiskOn     bool    `json:"disk_on"`
	DiskFiles  int64   `json:"disk_files"`
	DiskMiB    float64 `json:"disk_mib"`
	DiskCapMiB float64 `json:"disk_cap_mib"`
	// Requests is the requests Strata keeps a record of (up to 500), and
	// RequestsReused those that reused any of their prompt.
	Requests       int64 `json:"requests"`
	RequestsReused int64 `json:"requests_reused"`
}

// StrataTotals is Strata's totals since its engine started.
type StrataTotals struct {
	// Since is when the engine started, unix seconds.
	Since        float64 `json:"since"`
	Requests     int64   `json:"requests"`
	PromptTokens int64   `json:"prompt_tokens"`
	// Reused is the prompt tokens taken from a slot or the conversation
	// cache instead of being read.
	Reused int64 `json:"reused"`
}

// StrataRequest is Strata's record of one finished request. Fields Strata
// leaves out, as an older version may, are nil.
type StrataRequest struct {
	ID           string  `json:"id"`
	Time         float64 `json:"time"` // when Strata started on it, unix seconds
	DurationS    float64 `json:"duration_s"`
	PromptTokens int64   `json:"prompt_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	// FirstTokenS is the time to the first token on Strata's own clock.
	FirstTokenS *float64 `json:"first_engine_token_s"`
	// HitRate is the share of expert lookups found in VRAM. The rest were
	// read from RAM.
	HitRate *float64 `json:"hit_rate"`
	// PCIeShare is the share of expert work read over PCIe or done by
	// another GPU.
	PCIeShare *float64 `json:"pcie_share"`
	// Recoveries is how often Strata restarted the thinking because it was
	// repeating itself.
	Recoveries int64 `json:"reasoning_recoveries"`
	// RepeatCoverage is the share of recent thinking words inside passages
	// seen three times, at the last check.
	RepeatCoverage float64 `json:"reasoning_repeat_coverage"`
	// FileMB is the expert data read from disk, in MB.
	FileMB *float64 `json:"file_mb"`
}

// FetchStrata reads a Strata model's /metrics, through llama-swap's
// /upstream/<model>/metrics. Like FetchProps, call it only while the model
// is ready. Another server gives an error.
func (m *Monitor) FetchStrata(ctx context.Context, model string) (Strata, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return getUpstream(m, ctx, model, "metrics", parseStrata)
}

func parseStrata(r io.Reader) (Strata, error) {
	var x struct {
		Engine   map[string]any  `json:"engine"`
		Requests []StrataRequest `json:"requests"`
		Live     struct {
			Slots []StrataSlot `json:"slots"`
		} `json:"live"`
		Conversations *struct {
			StrataConversations
			// Strata's names, which are less clear than ours.
			Slots *int64 `json:"slots"`
		} `json:"conversation_cache"`
		Totals *StrataTotals `json:"totals"`
	}
	if err := json.NewDecoder(r).Decode(&x); err != nil {
		return Strata{}, fmt.Errorf("reading Strata's /metrics: %w", err)
	}
	if x.Engine == nil {
		return Strata{}, fmt.Errorf("/metrics isn't Strata's")
	}
	s := Strata{Engine: x.Engine, Requests: x.Requests}
	if x.Live.Slots != nil || x.Conversations != nil || x.Totals != nil {
		s.Cache = &StrataCache{Slots: x.Live.Slots, Totals: x.Totals}
		if s.Cache.Slots == nil {
			s.Cache.Slots = []StrataSlot{}
		}
		if c := x.Conversations; c != nil {
			conv := c.StrataConversations
			conv.MaxParked = c.Slots
			if n, ok := x.Engine["conversation_cache_min_tokens"].(float64); ok {
				m := int64(n)
				conv.MinTokens = &m
			}
			if conv.Refused == nil {
				conv.Refused = map[string]int64{}
			}
			s.Cache.Conversations = &conv
		}
	}
	return s, nil
}

// Loaded reports whether the engine has loaded. Before then, Strata reports
// only the model's name, context and whether it takes images.
func (s Strata) Loaded() bool {
	_, ok := s.Engine["version"]
	return ok
}

// AllExpertsInVRAM reports whether the engine has a VRAM slot for every
// expert. The GPU then runs every expert itself, Strata counts no expert
// lookups, and its records give no hit rate or PCIe share. Engines that don't
// report "experts" never count.
func (s Strata) AllExpertsInVRAM() bool {
	experts, _ := s.Engine["experts"].(float64)
	slots, _ := s.Engine["expert_slots"].(float64)
	return experts > 0 && slots >= experts
}

// ArgsAllExpertsInVRAM is AllExpertsInVRAM for a stored command, from the
// engine settings SettingArgs added to it.
func ArgsAllExpertsInVRAM(args []string) bool {
	engine := map[string]any{}
	for _, a := range args {
		for _, k := range []string{"experts", "expert_slots"} {
			if v, ok := strings.CutPrefix(a, "--strata."+k+"="); ok {
				if n, err := strconv.ParseFloat(v, 64); err == nil {
					engine[k] = n
				}
			}
		}
	}
	return Strata{Engine: engine}.AllExpertsInVRAM()
}

// engineState is the engine fields that describe the moment, not the
// settings: the model's name and version are known elsewhere, and free VRAM
// changes as the engine runs.
var engineState = []string{"model", "version", "engine", "vram_free_mib", "drafting_note"}

// SettingArgs turns the engine's settings into arguments such as
// "--strata.kv=int8", sorted by name, to add to the model's command. The
// command alone only names Strata's config file, so without these a changed
// config would look like the same settings.
func (s Strata) SettingArgs() []string {
	var out []string
	for k, v := range s.Engine {
		if slices.Contains(engineState, k) {
			continue
		}
		var text string
		switch v := v.(type) {
		case string:
			text = v
		case float64, bool, nil:
			b, _ := json.Marshal(v)
			text = string(b)
		default:
			continue // lists and objects aren't settings
		}
		out = append(out, "--strata."+k+"="+text)
	}
	slices.SortFunc(out, strings.Compare)
	return out
}
