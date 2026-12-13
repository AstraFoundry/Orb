package jsonschema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Profile selects which extra rules a schema must satisfy.
type Profile int

const (
	// SettingsForm is a plugin settings form (spec §5): a flat object,
	// each property a string, integer, number, or boolean, with a title.
	SettingsForm Profile = iota
	// Props is a widget props schema: scalars, arrays of scalars, and one
	// level of nested objects.
	Props
)

// Problem is one thing wrong with a schema or a value.
type Problem struct {
	Path    string
	Message string
	Hint    string
}

// CheckSchema reports every way raw leaves the subset for profile.
func CheckSchema(raw json.RawMessage, profile Profile) []Problem {
	if profile != SettingsForm && profile != Props {
		return []Problem{{Message: "Unknown schema profile.", Hint: "Use the settings form or the props profile."}}
	}
	node, problems := parseNode(raw, "")
	if node.broken {
		return problems
	}
	problems = append(problems, checkNode(node, profile, "", 0)...)
	return problems
}

// Validate checks value against a subset schema and returns every problem.
func Validate(schema, value json.RawMessage) []Problem {
	node, problems := parseNode(schema, "")
	if node.broken {
		if len(problems) == 0 {
			return []Problem{{Message: "Fix the schema before checking values.", Hint: "Use a JSON Schema object from the subset."}}
		}
		return problems
	}
	return validateNode(node, bytes.TrimSpace(value), "")
}

// Defaults returns a JSON object of the schema's default values.
// An unreadable schema returns nil.
func Defaults(schema json.RawMessage) json.RawMessage {
	node, problems := parseNode(schema, "")
	if node.broken || len(problems) > 0 && node.Type != "object" {
		return nil
	}
	if node.Type != "object" {
		return nil
	}
	out := map[string]json.RawMessage{}
	for key, child := range node.Properties {
		if len(bytes.TrimSpace(child.Default)) > 0 {
			out[key] = child.Default
		}
	}
	if len(out) == 0 {
		return json.RawMessage(`{}`)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return encoded
}

// Merge shallow-merges patch onto values. A null in patch removes that key.
// Both arguments must be JSON objects. An empty value is an empty object.
func Merge(values, patch json.RawMessage) (json.RawMessage, error) {
	base, err := objectMap(values, true)
	if err != nil {
		return nil, fmt.Errorf("jsonschema: values: %w", err)
	}
	over, err := objectMap(patch, true)
	if err != nil {
		return nil, fmt.Errorf("jsonschema: patch: %w", err)
	}
	for key, value := range over {
		if string(bytes.TrimSpace(value)) == "null" {
			delete(base, key)
			continue
		}
		base[key] = value
	}
	encoded, err := json.Marshal(base)
	if err != nil {
		return nil, fmt.Errorf("jsonschema: merge: %w", err)
	}
	return encoded, nil
}

type node struct {
	broken        bool
	Type          string
	hasProperties bool
	Properties    map[string]node
	Required      []string
	Enum          []json.RawMessage
	XLabels       []string
	hasXLabels    bool
	hasMinimum    bool
	hasMaximum    bool
	Minimum       float64
	Maximum       float64
	hasMaxLength  bool
	MaxLength     int
	hasDefault    bool
	Default       json.RawMessage
	Title         string
	hasTitle      bool
	Description   string
	hasItems      bool
	Items         *node
	keys          []string
}

var schemaKeys = map[string]bool{
	"type": true, "properties": true, "required": true, "enum": true, "x-labels": true,
	"minimum": true, "maximum": true, "maxLength": true, "default": true,
	"title": true, "description": true, "items": true,
}

func parseNode(raw json.RawMessage, path string) (node, []Problem) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return node{broken: true}, []Problem{at(path, "Use a JSON object for this schema.", "Start it with a type.")}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || !isObject(raw) {
		return node{broken: true}, []Problem{at(path, "Use a JSON object for this schema.", "Objects are wrapped in braces.")}
	}
	var problems []Problem
	var unknown []string
	for key := range obj {
		if !schemaKeys[key] {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		problems = append(problems, at(join(path, key), fmt.Sprintf("Remove %q. This form does not use it.", key), "Keep to type, properties, required, enum, bounds, and labels."))
	}
	n := node{Properties: map[string]node{}}
	if rawType, ok := obj["type"]; ok {
		var typ string
		if err := json.Unmarshal(rawType, &typ); err != nil || typ == "" {
			problems = append(problems, at(join(path, "type"), "Use one type: object, string, integer, number, boolean, or array.", "A list of types is outside this subset."))
			n.broken = true
		} else {
			n.Type = typ
		}
	} else {
		problems = append(problems, at(path, "Set the schema type.", "Use object, string, integer, number, boolean, or array."))
		n.broken = true
	}
	if rawProps, ok := obj["properties"]; ok {
		n.hasProperties = true
		var props map[string]json.RawMessage
		if err := json.Unmarshal(rawProps, &props); err != nil || !isObject(rawProps) {
			problems = append(problems, at(join(path, "properties"), "Properties must be an object of fields.", "Each field is a schema."))
			n.broken = true
		} else {
			names := make([]string, 0, len(props))
			for name := range props {
				names = append(names, name)
			}
			sort.Strings(names)
			n.keys = names
			for _, name := range names {
				child, childProblems := parseNode(props[name], join(path, name))
				problems = append(problems, childProblems...)
				n.Properties[name] = child
			}
		}
	}
	if rawReq, ok := obj["required"]; ok {
		if err := json.Unmarshal(rawReq, &n.Required); err != nil {
			problems = append(problems, at(join(path, "required"), "Required must be a list of field names.", "Use an array of strings."))
			n.broken = true
		}
	}
	if rawEnum, ok := obj["enum"]; ok {
		if err := json.Unmarshal(rawEnum, &n.Enum); err != nil || !isArray(rawEnum) {
			problems = append(problems, at(join(path, "enum"), "Enum must be a list of values.", "Each value matches the field's type."))
			n.broken = true
		}
	}
	if rawLabels, ok := obj["x-labels"]; ok {
		n.hasXLabels = true
		if err := json.Unmarshal(rawLabels, &n.XLabels); err != nil {
			problems = append(problems, at(join(path, "x-labels"), "Labels must be a list of strings.", "Give one label for each enum value."))
			n.broken = true
		}
	}
	if rawMin, ok := obj["minimum"]; ok {
		n.hasMinimum = true
		if err := json.Unmarshal(rawMin, &n.Minimum); err != nil {
			problems = append(problems, at(join(path, "minimum"), "Minimum must be a number.", "Use a number, not a string."))
			n.broken = true
		}
	}
	if rawMax, ok := obj["maximum"]; ok {
		n.hasMaximum = true
		if err := json.Unmarshal(rawMax, &n.Maximum); err != nil {
			problems = append(problems, at(join(path, "maximum"), "Maximum must be a number.", "Use a number, not a string."))
			n.broken = true
		}
	}
	if rawLen, ok := obj["maxLength"]; ok {
		n.hasMaxLength = true
		if err := json.Unmarshal(rawLen, &n.MaxLength); err != nil {
			problems = append(problems, at(join(path, "maxLength"), "maxLength must be a whole number.", "Count characters, not bytes."))
			n.broken = true
		}
	}
	if rawDefault, ok := obj["default"]; ok {
		n.hasDefault = true
		n.Default = rawDefault
	}
	if rawTitle, ok := obj["title"]; ok {
		n.hasTitle = true
		if err := json.Unmarshal(rawTitle, &n.Title); err != nil {
			problems = append(problems, at(join(path, "title"), "Title must be a string.", "Shorten it to 40 characters on a settings form."))
			n.broken = true
		}
	}
	if rawDesc, ok := obj["description"]; ok {
		if err := json.Unmarshal(rawDesc, &n.Description); err != nil {
			problems = append(problems, at(join(path, "description"), "Description must be a string.", "Use it as the tooltip."))
			n.broken = true
		}
	}
	if rawItems, ok := obj["items"]; ok {
		n.hasItems = true
		child, childProblems := parseNode(rawItems, join(path, "items"))
		problems = append(problems, childProblems...)
		n.Items = &child
	}
	return n, problems
}

func checkNode(n node, profile Profile, path string, depth int) []Problem {
	if n.broken {
		return nil
	}
	var problems []Problem
	switch n.Type {
	case "object":
		if depth > 0 && profile == SettingsForm {
			problems = append(problems, at(path, "This form draws flat fields only.", "Remove the nested object."))
			return problems
		}
		if depth > 1 {
			problems = append(problems, at(path, "Nest objects at most one level.", "Move the inner object up, or use a scalar."))
			return problems
		}
		if profile == SettingsForm && !n.hasProperties {
			problems = append(problems, at(path, "List the fields under properties.", "Each field needs a title."))
		}
		if n.hasItems {
			problems = append(problems, at(join(path, "items"), "An object has no items.", "Use properties for its fields."))
		}
		seen := map[string]bool{}
		for _, name := range n.Required {
			if name == "" || !n.hasProperties || !containsKey(n, name) {
				problems = append(problems, at(join(path, "required"), fmt.Sprintf("Required names a field that exists. %q does not.", name), "Remove it or add the field."))
			}
			if seen[name] {
				problems = append(problems, at(join(path, "required"), fmt.Sprintf("Required lists %q once.", name), "Drop the duplicate."))
			}
			seen[name] = true
		}
		for _, name := range n.keys {
			child := n.Properties[name]
			childPath := join(path, name)
			if profile == SettingsForm {
				problems = append(problems, checkSettingsField(child, childPath, name)...)
			}
			problems = append(problems, checkNode(child, profile, childPath, depth+1)...)
		}
	case "string", "integer", "number", "boolean":
		problems = append(problems, checkScalar(n, profile, path)...)
	case "array":
		if profile == SettingsForm {
			problems = append(problems, at(path, "This form does not draw lists.", "Use a string, number, or boolean."))
			return problems
		}
		if depth == 0 {
			problems = append(problems, at(path, "The root schema is an object.", "Wrap the list in a property."))
		}
		if !n.hasItems {
			problems = append(problems, at(path, "A list needs items.", "Set items.type to string, integer, number, or boolean."))
		} else if n.Items == nil || (n.Items.Type != "string" && n.Items.Type != "integer" && n.Items.Type != "number" && n.Items.Type != "boolean") {
			problems = append(problems, at(join(path, "items"), "A list holds scalars only.", "Use string, integer, number, or boolean."))
		} else {
			problems = append(problems, checkScalar(*n.Items, Props, join(path, "items"))...)
		}
	default:
		problems = append(problems, at(join(path, "type"), fmt.Sprintf("Use object, string, integer, number, boolean, or array, not %q.", n.Type), "Those are the types this form draws."))
	}
	return problems
}

func checkSettingsField(n node, path, name string) []Problem {
	if n.Type == "object" || n.Type == "array" || n.Type == "" {
		return nil
	}
	var problems []Problem
	if !n.hasTitle || strings.TrimSpace(n.Title) == "" {
		problems = append(problems, at(path, fmt.Sprintf("Give %s a title.", name), "The form uses the title as the label."))
	} else if utf8.RuneCountInString(n.Title) > 40 {
		problems = append(problems, at(path, fmt.Sprintf("Keep the title of %s to 40 characters.", name), "Shorten the label."))
	}
	switch n.Type {
	case "string":
		if len(n.Enum) == 0 {
			if !n.hasMaxLength || n.MaxLength < 1 || n.MaxLength > 200 {
				problems = append(problems, at(path, fmt.Sprintf("Cap %s at 200 characters.", name), "Set maxLength to 200 or less."))
			}
		} else if n.hasMaxLength && (n.MaxLength < 1 || n.MaxLength > 200) {
			problems = append(problems, at(path, fmt.Sprintf("Cap %s at 200 characters.", name), "Set maxLength to 200 or less."))
		}
	case "integer", "number":
		if !n.hasMinimum || !n.hasMaximum {
			problems = append(problems, at(path, fmt.Sprintf("Give %s a minimum and a maximum.", name), "A stepper needs both bounds."))
		}
	}
	return problems
}

func checkScalar(n node, profile Profile, path string) []Problem {
	var problems []Problem
	if n.hasProperties || n.hasItems {
		problems = append(problems, at(path, fmt.Sprintf("A %s has no properties or items.", n.Type), "Remove them."))
	}
	if n.Type == "boolean" && (len(n.Enum) > 0 || n.hasXLabels) {
		problems = append(problems, at(path, "A boolean is a switch and takes no enum.", "Remove enum and x-labels."))
	}
	if n.hasXLabels && len(n.Enum) == 0 {
		problems = append(problems, at(path, "Labels belong on an enum.", "Add enum, or remove x-labels."))
	}
	if n.hasXLabels && len(n.Enum) > 0 && len(n.XLabels) != len(n.Enum) {
		problems = append(problems, at(path, "Give one label for each enum value.", "x-labels and enum must be the same length."))
	}
	if profile == SettingsForm {
		for _, label := range n.XLabels {
			if utf8.RuneCountInString(label) > 40 {
				problems = append(problems, at(path, "Keep each option label to 40 characters.", "Shorten x-labels."))
				break
			}
		}
	}
	if n.hasMinimum && n.hasMaximum && n.Minimum > n.Maximum {
		problems = append(problems, at(path, "Minimum must not be above maximum.", "Swap the bounds."))
	}
	if n.Type == "integer" {
		if n.hasMinimum && n.Minimum != float64(int64(n.Minimum)) {
			problems = append(problems, at(path, "An integer bound must be a whole number.", "Drop the fraction on minimum."))
		}
		if n.hasMaximum && n.Maximum != float64(int64(n.Maximum)) {
			problems = append(problems, at(path, "An integer bound must be a whole number.", "Drop the fraction on maximum."))
		}
	}
	if n.hasMaxLength && n.MaxLength < 1 {
		problems = append(problems, at(path, "maxLength must be at least 1.", "Remove it, or set a positive cap."))
	}
	for _, value := range n.Enum {
		if kindOf(value) != n.Type && !(n.Type == "number" && kindOf(value) == "integer") {
			problems = append(problems, at(path, fmt.Sprintf("Each enum value must be a %s.", n.Type), "Fix the value that does not match."))
			break
		}
		if n.Type == "string" {
			text, _ := unstring(value)
			if utf8.RuneCountInString(text) > 200 && profile == SettingsForm {
				problems = append(problems, at(path, "Keep each option to 200 characters.", "Shorten the enum value."))
			}
			if n.hasMaxLength && utf8.RuneCountInString(text) > n.MaxLength {
				problems = append(problems, at(path, "An enum value is longer than maxLength.", "Shorten it or raise the cap."))
			}
		}
	}
	if n.hasDefault {
		for _, problem := range validateNode(n, n.Default, path) {
			problem.Message = "The default is outside the field. " + problem.Message
			problems = append(problems, problem)
		}
	}
	return problems
}

func validateNode(n node, value json.RawMessage, path string) []Problem {
	value = bytes.TrimSpace(value)
	if n.broken {
		return []Problem{at(path, "Fix the schema before checking values.", "Use a type this form understands.")}
	}
	if len(value) == 0 || string(value) == "null" {
		name := fieldName(path)
		return []Problem{at(path, fmt.Sprintf("%s needs a value.", name), "Null is not a value this form saves.")}
	}
	switch n.Type {
	case "object":
		if !isObject(value) {
			return []Problem{at(path, fmt.Sprintf("%s must be an object.", fieldName(path)), "Use a JSON object.")}
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(value, &obj); err != nil {
			return []Problem{at(path, fmt.Sprintf("%s must be an object.", fieldName(path)), "Use a JSON object.")}
		}
		var problems []Problem
		if n.hasProperties {
			var extra []string
			for key := range obj {
				if _, ok := n.Properties[key]; !ok {
					extra = append(extra, key)
				}
			}
			sort.Strings(extra)
			for _, key := range extra {
				problems = append(problems, at(join(path, key), fmt.Sprintf("There is no field named %s.", key), "Remove it."))
			}
		}
		for _, name := range n.Required {
			raw, ok := obj[name]
			if !ok || len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
				problems = append(problems, at(join(path, name), fmt.Sprintf("%s is required.", name), "Set it."))
			}
		}
		for key, child := range n.Properties {
			raw, ok := obj[key]
			if !ok {
				continue
			}
			problems = append(problems, validateNode(child, raw, join(path, key))...)
		}
		return problems
	case "array":
		if !isArray(value) {
			return []Problem{at(path, fmt.Sprintf("%s must be a list.", fieldName(path)), "Use a JSON array.")}
		}
		var items []json.RawMessage
		if err := json.Unmarshal(value, &items); err != nil {
			return []Problem{at(path, fmt.Sprintf("%s must be a list.", fieldName(path)), "Use a JSON array.")}
		}
		var problems []Problem
		if n.Items == nil {
			return []Problem{at(path, "A list needs items.", "Set items.type to string, integer, number, or boolean.")}
		}
		for i, item := range items {
			problems = append(problems, validateNode(*n.Items, item, fmt.Sprintf("%s[%d]", path, i))...)
		}
		return problems
	case "string":
		if kindOf(value) != "string" {
			return []Problem{at(path, fmt.Sprintf("%s must be text.", fieldName(path)), "Wrap it in quotes.")}
		}
		text, _ := unstring(value)
		return scalarBounds(n, path, text, 0, false, value)
	case "integer":
		if kindOf(value) != "integer" {
			return []Problem{at(path, fmt.Sprintf("%s must be a whole number.", fieldName(path)), "Drop the fraction.")}
		}
		number, _ := strconv.ParseFloat(string(bytes.TrimSpace(value)), 64)
		return scalarBounds(n, path, "", number, true, value)
	case "number":
		kind := kindOf(value)
		if kind != "integer" && kind != "number" {
			return []Problem{at(path, fmt.Sprintf("%s must be a number.", fieldName(path)), "Use digits.")}
		}
		number, _ := strconv.ParseFloat(string(bytes.TrimSpace(value)), 64)
		return scalarBounds(n, path, "", number, true, value)
	case "boolean":
		if kindOf(value) != "boolean" {
			return []Problem{at(path, fmt.Sprintf("%s must be true or false.", fieldName(path)), "Use a boolean.")}
		}
		return nil
	default:
		return []Problem{at(path, "Fix the schema before checking values.", "Use a type this form understands.")}
	}
}

func scalarBounds(n node, path, text string, number float64, numeric bool, raw json.RawMessage) []Problem {
	name := fieldName(path)
	var problems []Problem
	if len(n.Enum) > 0 && !enumHas(n.Enum, raw) {
		problems = append(problems, at(path, fmt.Sprintf("%s must be one of the listed values.", name), "Pick an enum value."))
	}
	if !numeric && n.hasMaxLength && utf8.RuneCountInString(text) > n.MaxLength {
		problems = append(problems, at(path, fmt.Sprintf("Keep %s to %d characters.", name, n.MaxLength), "Shorten the text."))
	}
	if numeric && n.hasMinimum && number < n.Minimum {
		problems = append(problems, at(path, fmt.Sprintf("%s must be at least %s.", name, formatNum(n.Minimum)), "Raise the value."))
	}
	if numeric && n.hasMaximum && number > n.Maximum {
		problems = append(problems, at(path, fmt.Sprintf("%s must be at most %s.", name, formatNum(n.Maximum)), "Lower the value."))
	}
	return problems
}

func at(path, message, hint string) Problem {
	return Problem{Path: path, Message: message, Hint: hint}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func fieldName(path string) string {
	if path == "" {
		return "The value"
	}
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[i+1:]
	}
	return path
}

func containsKey(n node, name string) bool {
	_, ok := n.Properties[name]
	return ok
}

func isObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{'
}

func isArray(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '['
}

func kindOf(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	switch raw[0] {
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	case 'n':
		return "null"
	case '[':
		return "array"
	case '{':
		return "object"
	default:
		if bytes.ContainsAny(raw, ".eE") {
			return "number"
		}
		return "integer"
	}
}

func unstring(raw json.RawMessage) (string, bool) {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", false
	}
	return text, true
}

func enumHas(enum []json.RawMessage, raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	for _, value := range enum {
		if bytes.Equal(bytes.TrimSpace(value), raw) {
			return true
		}
	}
	return false
}

func formatNum(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func objectMap(raw json.RawMessage, emptyOK bool) (map[string]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		if emptyOK {
			return map[string]json.RawMessage{}, nil
		}
		return nil, fmt.Errorf("expected an object")
	}
	if !isObject(raw) {
		return nil, fmt.Errorf("expected an object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		obj = map[string]json.RawMessage{}
	}
	return obj, nil
}
