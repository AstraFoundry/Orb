package acp

import (
	"context"
	"fmt"
	"slices"

	acp "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
)

func modesAndModels(modes *acp.SessionModeState, opts []acp.SessionConfigOption) (modeIDs, modelIDs []string) {
	seenMode := map[string]struct{}{}
	addMode := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seenMode[id]; ok {
			return
		}
		seenMode[id] = struct{}{}
		modeIDs = append(modeIDs, id)
	}
	if modes != nil {
		for _, m := range modes.AvailableModes {
			addMode(string(m.Id))
		}
	}
	for _, opt := range opts {
		sel := opt.Select
		if sel == nil {
			continue
		}
		cat := ""
		if sel.Category != nil {
			cat = string(*sel.Category)
		}
		id := string(sel.Id)
		values := selectValues(sel.Options)
		switch {
		case cat == string(acp.SessionConfigOptionCategoryMode) || (cat == "" && id == "mode"):
			if sel.CurrentValue != "" {
				addMode(string(sel.CurrentValue))
			}
			for _, v := range values {
				addMode(v)
			}
		}
	}
	if model := modelOption(opts); model != nil {
		modelIDs = currentFirst(string(model.CurrentValue), selectValues(model.Options))
	}
	return modeIDs, modelIDs
}

func modelOption(opts []acp.SessionConfigOption) *acp.SessionConfigOptionSelect {
	for _, opt := range opts {
		sel := opt.Select
		if sel != nil && ((sel.Category != nil && *sel.Category == acp.SessionConfigOptionCategoryModel) ||
			((sel.Category == nil || *sel.Category == "") && sel.Id == "model")) {
			return sel
		}
	}
	return nil
}

// Configure the isolated ACP session before exposing it as ready for a prompt.
// The current session, not the catalog probe, is authoritative for model IDs.
func selectModel(ctx context.Context, p *peer, id acp.SessionId, opts []acp.SessionConfigOption, model string) error {
	opt := modelOption(opts)
	if opt == nil {
		return fmt.Errorf("agent did not advertise a model selector: %w", gateway.ErrModel)
	}
	if string(opt.CurrentValue) == model {
		return nil
	}
	if !slices.Contains(selectValues(opt.Options), model) {
		return fmt.Errorf("model is absent from the session options: %w", gateway.ErrModel)
	}
	result, err := p.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: id, ConfigId: opt.Id, Value: acp.SessionConfigValueId(model),
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("set ACP model: %w: %w", gateway.ErrModel, err)
	}
	for _, confirmed := range result.ConfigOptions {
		if confirmed.Select != nil && confirmed.Select.Id == opt.Id && string(confirmed.Select.CurrentValue) == model {
			return nil
		}
	}
	return fmt.Errorf("agent did not confirm its selected model: %w", gateway.ErrModel)
}

func selectValues(opts acp.SessionConfigSelectOptions) []string {
	var out []string
	if opts.Ungrouped != nil {
		for _, o := range *opts.Ungrouped {
			out = append(out, string(o.Value))
		}
	}
	if opts.Grouped != nil {
		for _, g := range *opts.Grouped {
			for _, o := range g.Options {
				out = append(out, string(o.Value))
			}
		}
	}
	return out
}

func currentFirst(cur string, vals []string) []string {
	out := make([]string, 0, len(vals)+1)
	seen := map[string]struct{}{}
	add := func(v string) {
		if v == "" {
			return
		}
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	add(cur)
	for _, v := range vals {
		add(v)
	}
	return out
}
