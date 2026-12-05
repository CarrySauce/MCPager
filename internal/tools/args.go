package tools

import (
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// withAccount starts an argv with -a and the account. Every tool but
// list_accounts names one, so a call cannot fall through to a CLI default.
func withAccount(account string, cmd ...string) ([]string, error) {
	if account == "" {
		return nil, fmt.Errorf("account is required; call list_accounts for the names")
	}
	if err := oneLine("account", account); err != nil {
		return nil, err
	}
	if strings.HasPrefix(account, "-") {
		return nil, fmt.Errorf("invalid account name")
	}
	args := []string{"-a", account}
	args = append(args, cmd...)
	return args, nil
}

// appendFolder adds --flag=folder when the folder is set.
func appendFolder(args []string, flag, folder string) ([]string, error) {
	if folder == "" {
		return args, nil
	}
	return appendLine(args, flag, folder)
}

// appendPositionals adds -- and every value. At least one is required.
func appendPositionals(args []string, values []string, what string) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("%s needs at least one id", what)
	}
	out := append(args, "--")
	for _, value := range values {
		if value == "" {
			return nil, fmt.Errorf("%s has an empty id", what)
		}
		if err := oneLine(what, value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func enumHas(values []any, s string) bool {
	for _, v := range values {
		if v == s {
			return true
		}
	}
	return false
}

// inferSchema is the SDK's schema for In, which a tool can then narrow.
func inferSchema[In any]() *jsonschema.Schema {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err)
	}
	return schema
}

// arraySchema is the inferred schema for In with each named property a
// plain array. A slice field infers as array or null, and these are required.
func arraySchema[In any](props ...string) *jsonschema.Schema {
	schema := inferSchema[In]()
	requireArray(schema, props...)
	return schema
}

func requireArray(schema *jsonschema.Schema, props ...string) {
	for _, prop := range props {
		field := schema.Properties[prop]
		if field == nil {
			panic("schema has no " + prop)
		}
		field.Types = nil
		field.Type = "array"
		field.MinItems = jsonschema.Ptr(1)
	}
}

func setEnum(schema *jsonschema.Schema, prop string, values []any) {
	field := schema.Properties[prop]
	if field == nil {
		panic("schema has no " + prop)
	}
	field.Enum = values
}

func setItemEnum(schema *jsonschema.Schema, prop string, values []any) {
	field := schema.Properties[prop]
	if field == nil || field.Items == nil {
		panic("schema has no array " + prop)
	}
	field.Items.Enum = values
}

func appendEq(args []string, flag, value string) ([]string, error) {
	if err := noNUL(flag, value); err != nil {
		return nil, err
	}
	return append(args, "--"+flag+"="+value), nil
}

func appendLine(args []string, flag, value string) ([]string, error) {
	if err := oneLine(flag, value); err != nil {
		return nil, err
	}
	return append(args, "--"+flag+"="+value), nil
}

func appendLines(args []string, flag string, values []string) ([]string, error) {
	for _, value := range values {
		var err error
		args, err = appendLine(args, flag, value)
		if err != nil {
			return nil, err
		}
	}
	return args, nil
}

func appendPositional(args []string, value, what string) ([]string, error) {
	if value == "" {
		return nil, fmt.Errorf("%s is required", what)
	}
	if err := oneLine(what, value); err != nil {
		return nil, err
	}
	return append(args, "--", value), nil
}

func appendPage(args []string, page, pageSize *int, pageToken string) ([]string, error) {
	if page != nil {
		args = append(args, fmt.Sprintf("--page=%d", *page))
	}
	if pageSize != nil {
		args = append(args, fmt.Sprintf("--page-size=%d", *pageSize))
	}
	if pageToken != "" {
		var err error
		args, err = appendLine(args, "page-token", pageToken)
		if err != nil {
			return nil, err
		}
	}
	return args, nil
}

func oneLine(name, value string) error {
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("%s must be a single line", name)
	}
	return nil
}

func noNUL(name, value string) error {
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("%s contains a NUL byte", name)
	}
	return nil
}
