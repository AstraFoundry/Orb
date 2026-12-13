package plugins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// A plugin's settings are a JSON Schema object (spec §5). The page draws
// one row per property, in the order the schema lists them, with the
// control the property's type asks for: a switch for a boolean, a choice
// for an enum (a dropdown past two options), a slider for a bounded
// number, a field for text.

type formState struct {
	plugin  domain.PluginID
	text    map[string]*string
	selects map[string]*kit.SelectState
	numbers map[string]*float64
	// held are sliders being dragged and fields being typed in: they save
	// when let go or left.
	held map[string]bool
}

type property struct {
	Key         string
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Type        string          `json:"type"`
	Enum        []string        `json:"enum"`
	EnumTitles  []string        `json:"enumTitles"`
	Minimum     *float64        `json:"minimum"`
	Maximum     *float64        `json:"maximum"`
	Unit        string          `json:"unit"`
	Default     json.RawMessage `json:"default"`
}

// properties reads a schema's properties in the order it lists them.
func properties(schema json.RawMessage) []property {
	var obj struct {
		Properties json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(schema, &obj) != nil || len(obj.Properties) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(obj.Properties))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var out []property
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		key, _ := tok.(string)
		var p property
		if dec.Decode(&p) != nil {
			return out
		}
		p.Key = key
		if p.Title == "" {
			p.Title = key
		}
		out = append(out, p)
	}
	return out
}

func settingsForm(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *formState, p domain.Plugin) {
	if st.plugin != p.ID {
		*st = formState{plugin: p.ID, text: map[string]*string{}, selects: map[string]*kit.SelectState{}, numbers: map[string]*float64{}, held: map[string]bool{}}
	}
	values := map[string]json.RawMessage{}
	_ = json.Unmarshal(p.Settings.Values, &values)
	patched := map[string]domain.PluginID{}
	for _, pt := range p.Patched {
		patched[pt.Key] = pt.By
		values[pt.Key] = pt.Value
	}
	save := func(key string, v any) {
		next := map[string]json.RawMessage{}
		_ = json.Unmarshal(p.Settings.Values, &next)
		next[key], _ = json.Marshal(v)
		raw, _ := json.Marshal(next)
		if err := store.Orb.ConfigurePlugin(p.ID, raw); err != nil {
			c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
		}
	}
	kit.Rows(c, t, func() {
		for _, prop := range properties(p.Settings.Schema) {
			prop := prop
			current := values[prop.Key]
			if len(current) == 0 {
				current = prop.Default
			}
			kit.Row(c.Key(prop.Key)).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
					kit.Label(c, t, prop.Title, prop.Description)
					if by, ok := patched[prop.Key]; ok {
						name := string(by)
						if bp, found := store.Plugin(by); found {
							name = bp.Name
						}
						ui.Text(c, fmt.Sprintf(cat.Text(copy.PluginPatchedBy), name)).FontSize(theme.Caption).TextColor(t.Faint)
					}
				})
				control(c, t, st, prop, current, save)
			})
		}
	})
}

func control(c *ui.Context, t theme.Tokens, st *formState, prop property, current json.RawMessage, save func(string, any)) {
	switch {
	case len(prop.Enum) > 0:
		var value string
		_ = json.Unmarshal(current, &value)
		title := func(i int) string {
			if i < len(prop.EnumTitles) {
				return prop.EnumTitles[i]
			}
			return prop.Enum[i]
		}
		if len(prop.Enum) == 2 {
			sel := max(0, indexOf(prop.Enum, value))
			was := sel
			kit.Segmented(c, &sel, title(0), title(1))
			if sel != was {
				save(prop.Key, prop.Enum[sel])
			}
			return
		}
		options := make([]kit.Option, len(prop.Enum))
		for i, v := range prop.Enum {
			options[i] = kit.Option{Value: v, Label: title(i)}
		}
		ss, ok := st.selects[prop.Key]
		if !ok {
			ss = &kit.SelectState{}
			st.selects[prop.Key] = ss
		}
		if kit.Select(c, t, ss, &value, options).Changed() {
			save(prop.Key, value)
		}
	case prop.Type == "boolean":
		var on bool
		_ = json.Unmarshal(current, &on)
		if sunbeam.Switch(c, &on).Label(prop.Title).Changed() {
			save(prop.Key, on)
		}
	case (prop.Type == "integer" || prop.Type == "number") && prop.Minimum != nil && prop.Maximum != nil:
		var v float64
		_ = json.Unmarshal(current, &v)
		n, ok := st.numbers[prop.Key]
		if !ok {
			n = &v
			st.numbers[prop.Key] = n
		}
		slider := sunbeam.Slider(c, n, *prop.Minimum, *prop.Maximum).Width(160).Label(prop.Title)
		held := slider.Pressed()
		if !held && !st.held[prop.Key] && !slider.Changed() {
			*n = v // Orb's value moved on its own
		}
		shown := *n
		if prop.Type == "integer" {
			shown = math.Round(shown)
		}
		label := strconv.FormatFloat(shown, 'f', -1, 64)
		if prop.Unit != "" {
			label += " " + prop.Unit
		}
		ui.Text(c, label).Font(theme.MonoFont).FontSize(theme.Caption).FontFeatures("tnum").TextColor(t.Muted).Width(64).TextAlign(ui.End)
		// A drag saves once, when let go; a key press saves at once.
		if (st.held[prop.Key] && !held || slider.Changed() && !held) && shown != v {
			if prop.Type == "integer" {
				save(prop.Key, int(shown))
			} else {
				save(prop.Key, shown)
			}
		}
		st.held[prop.Key] = held
	default:
		var v string
		_ = json.Unmarshal(current, &v)
		text, ok := st.text[prop.Key]
		if !ok {
			text = &v
			st.text[prop.Key] = text
		}
		in := ui.TextInput(c, text).Width(220).Height(34).FontSize(theme.Body).Label(prop.Title)
		sunbeam.Field(c, in)
		commit := func() {
			if *text != v {
				save(prop.Key, *text)
			}
		}
		in.OnSubmit(commit)
		focused := in.Focused()
		if st.held[prop.Key] && !focused {
			commit()
		}
		if !focused && !st.held[prop.Key] && *text != v {
			*text = v // Orb's value moved on its own
		}
		st.held[prop.Key] = focused
	}
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}
