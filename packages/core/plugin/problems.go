package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"orb.local/core/domain"
)

const manifestFile = "orb-plugin.json"

func problem(file string, line int, message, hint string) domain.PluginProblem {
	return domain.PluginProblem{File: file, Line: line, Message: message, Hint: hint}
}

func lineAt(data []byte, offset int) int {
	if offset < 0 {
		offset = 0
	}
	if offset > len(data) {
		offset = len(data)
	}
	return bytes.Count(data[:offset], []byte("\n")) + 1
}

func lineOf(data []byte, key string) int {
	i := bytes.Index(data, []byte(`"`+key+`"`))
	if i < 0 {
		return 0
	}
	return lineAt(data, i)
}

func jsonProblem(file string, data []byte, err error) domain.PluginProblem {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return problem(file, lineAt(data, int(syn.Offset)), "This is not valid JSON.", "Fix the syntax on this line.")
	}
	var typ *json.UnmarshalTypeError
	if errors.As(err, &typ) {
		field := typ.Field
		if field == "" {
			field = "A value"
		}
		return problem(file, lineAt(data, int(typ.Offset)), fmt.Sprintf("%s has the wrong JSON type.", field), "Use the type the spec shows for this field.")
	}
	return problem(file, 0, "This is not valid JSON.", "Fix the syntax and try again.")
}

func unknownField(err error) bool {
	return err != nil && bytes.Contains([]byte(err.Error()), []byte("unknown field"))
}
