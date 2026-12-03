package accounts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJoinByName(t *testing.T) {
	mail := []Row{
		{Name: "work", Default: true, Backends: []string{"imap"}, NotBuilt: []string{}},
		{Name: "mailonly", Backends: []string{"maildir"}, NotBuilt: []string{}},
	}
	calendar := []Row{
		{Name: "work", Default: true, Backends: []string{"caldav"}, NotBuilt: []string{}},
		{Name: "calonly", Backends: []string{"vdir"}, NotBuilt: []string{}},
	}
	contacts := []Row{
		{Name: "work", Backends: []string{"carddav"}, NotBuilt: []string{"jmap"}},
	}
	got := Join(mail, calendar, contacts)
	if len(got) != 3 {
		t.Fatalf("len %d: %+v", len(got), got)
	}
	if got[0].Name != "calonly" || got[0].Calendar == nil || got[0].Mail != nil || got[0].Contacts != nil {
		t.Fatalf("calonly: %+v", got[0])
	}
	if got[1].Name != "mailonly" || got[1].Mail == nil || got[1].Mail.Default || got[1].Calendar != nil {
		t.Fatalf("mailonly: %+v", got[1])
	}
	work := got[2]
	if work.Name != "work" || work.Mail == nil || !work.Mail.Default || work.Mail.Backends[0] != "imap" {
		t.Fatalf("work mail: %+v", work.Mail)
	}
	if work.Calendar == nil || work.Calendar.Backends[0] != "caldav" {
		t.Fatalf("work calendar: %+v", work.Calendar)
	}
	if work.Contacts == nil || work.Contacts.Default || work.Contacts.NotBuilt[0] != "jmap" {
		t.Fatalf("work contacts: %+v", work.Contacts)
	}
}

func TestApplyDescriptions(t *testing.T) {
	list := []Account{
		{Name: "mailonly", Mail: &Domain{Backends: []string{"maildir"}, NotBuilt: []string{}}},
		{Name: "work", Mail: &Domain{Backends: []string{"imap"}, NotBuilt: []string{}}},
	}
	got := ApplyDescriptions(list, map[string]string{
		"work":     " Work mail ",
		"ghost":    "Not a CLI account",
		"mailonly": "   ",
	})
	if len(got) != 2 {
		t.Fatalf("len %d: %+v", len(got), got)
	}
	if got[0].Name != "mailonly" || got[0].Description != "" || got[0].Mail == nil {
		t.Fatalf("mailonly: %+v", got[0])
	}
	if got[1].Name != "work" || got[1].Description != "Work mail" {
		t.Fatalf("work: %+v", got[1])
	}
	raw, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "description") {
		t.Fatalf("empty description was encoded: %s", raw)
	}
	raw, err = json.Marshal(got[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"description":"Work mail"`) {
		t.Fatalf("work json: %s", raw)
	}
	if ApplyDescriptions(nil, map[string]string{"work": "x"}) != nil {
		t.Fatal("nil list grew an account")
	}
}

func TestParseList(t *testing.T) {
	obj := map[string]any{
		"accounts": []any{
			map[string]any{"name": "work", "default": true, "backends": []any{"imap"}, "notBuilt": []any{}},
		},
	}
	rows, err := ParseList(obj)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "work" || !rows[0].Default || rows[0].Backends[0] != "imap" {
		t.Fatalf("%+v", rows)
	}
}

func TestParseListMissingArray(t *testing.T) {
	if _, err := ParseList(map[string]any{"code": "x"}); err == nil {
		t.Fatal("expected error")
	}
}
