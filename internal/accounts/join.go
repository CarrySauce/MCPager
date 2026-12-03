package accounts

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Row is one object from a CLI `account list` JSON document.
type Row struct {
	Name     string   `json:"name"`
	Default  bool     `json:"default"`
	Backends []string `json:"backends"`
	NotBuilt []string `json:"notBuilt"`
}

// Domain is one CLI's view of an account. A nil domain on Account means
// that CLI's configuration has no block with this name.
type Domain struct {
	Default  bool     `json:"default"`
	Backends []string `json:"backends"`
	NotBuilt []string `json:"notBuilt"`
}

// Account is one joined name. Mail, calendar, and contacts are independent.
// Description is set from the MCPager config when that name has one.
type Account struct {
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Mail        *Domain `json:"mail"`
	Calendar    *Domain `json:"calendar"`
	Contacts    *Domain `json:"contacts"`
}

// ParseList reads the `accounts` array of a CLI account-list object.
func ParseList(obj map[string]any) ([]Row, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Accounts *[]Row `json:"accounts"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Accounts == nil {
		return nil, fmt.Errorf("account list has no accounts array")
	}
	out := make([]Row, len(*parsed.Accounts))
	for i, row := range *parsed.Accounts {
		if row.Name == "" {
			return nil, fmt.Errorf("account list entry %d has no name", i)
		}
		row.Backends = nonNil(row.Backends)
		row.NotBuilt = nonNil(row.NotBuilt)
		out[i] = row
	}
	return out, nil
}

// Join unions account names. A name that exists in only one list is kept.
// Names are sorted. The order of rows inside one list does not matter.
func Join(mail, calendar, contacts []Row) []Account {
	mailBy := index(mail)
	calBy := index(calendar)
	cardBy := index(contacts)
	names := make([]string, 0, len(mailBy)+len(calBy)+len(cardBy))
	seen := map[string]struct{}{}
	for _, set := range []map[string]Row{mailBy, calBy, cardBy} {
		for name := range set {
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]Account, 0, len(names))
	for _, name := range names {
		account := Account{Name: name}
		if row, ok := mailBy[name]; ok {
			account.Mail = domain(row)
		}
		if row, ok := calBy[name]; ok {
			account.Calendar = domain(row)
		}
		if row, ok := cardBy[name]; ok {
			account.Contacts = domain(row)
		}
		out = append(out, account)
	}
	return out
}

// ApplyDescriptions sets Description from the MCPager config.
// A name that is not in list is ignored, and an empty description is ignored.
// Every account already in list is kept.
func ApplyDescriptions(list []Account, descriptions map[string]string) []Account {
	if len(list) == 0 || len(descriptions) == 0 {
		return list
	}
	for i := range list {
		desc := strings.TrimSpace(descriptions[list[i].Name])
		if desc == "" {
			continue
		}
		list[i].Description = desc
	}
	return list
}

func index(rows []Row) map[string]Row {
	out := make(map[string]Row, len(rows))
	for _, row := range rows {
		out[row.Name] = row
	}
	return out
}

func domain(row Row) *Domain {
	return &Domain{
		Default:  row.Default,
		Backends: nonNil(row.Backends),
		NotBuilt: nonNil(row.NotBuilt),
	}
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
