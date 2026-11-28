package tools

import (
	"fmt"
	"strings"
)

func withAccount(account string, cmd ...string) ([]string, error) {
	if err := oneLine("account", account); err != nil {
		return nil, err
	}
	if strings.HasPrefix(account, "-") {
		return nil, fmt.Errorf("invalid account name")
	}
	var args []string
	if account != "" {
		args = append(args, "-a", account)
	}
	args = append(args, cmd...)
	return args, nil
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
