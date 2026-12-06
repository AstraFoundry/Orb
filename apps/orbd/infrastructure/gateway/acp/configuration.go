package acp

import acp "github.com/coder/acp-go-sdk"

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
		case cat == string(acp.SessionConfigOptionCategoryModel) || (cat == "" && id == "model"):
			modelIDs = append(modelIDs, currentFirst(string(sel.CurrentValue), values)...)
		}
	}
	return modeIDs, modelIDs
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
