package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func registerContacts(server *mcp.Server, runner *cli.Runner) {
	add(server, &mcp.Tool{
		Name: "list_addressbooks",
		Description: "List address books by running `cardamum --json addressbook list`. " +
			"The id is what list_contacts and update_contact take as addressbook.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "addressbook", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "cardamum", args)
	})

	add(server, &mcp.Tool{
		Name: "list_contacts",
		Description: "List contacts by running `cardamum --json card list`. " +
			"Omit addressbook to use addressbook.default. The card id is what update_contact takes.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in listContactsInput) (any, error) {
		args, err := listContactArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "cardamum", args)
	})

	add(server, &mcp.Tool{
		Name: "update_contact",
		Description: "Edit a contact by running `cardamum --json card update`. " +
			"cardId comes from list_contacts. A field that is omitted is left as stored. " +
			"emails, when set, replace the card's email list. phones do the same.",
	}, func(ctx context.Context, in updateContactInput) (any, error) {
		args, err := updateContactArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "cardamum", args)
	})
}

type listContactsInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit to use the cardamum default account."`
	Addressbook string `json:"addressbook,omitempty" jsonschema:"Address book id from list_addressbooks. Omit to use addressbook.default."`
	Page        *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize    *int   `json:"pageSize,omitempty" jsonschema:"Cards per page. Zero lists every card."`
	PageToken   string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_contacts result."`
}

type updateContactInput struct {
	Account      string   `json:"account,omitempty" jsonschema:"Account name. Omit to use the cardamum default account."`
	Addressbook  string   `json:"addressbook,omitempty" jsonschema:"Address book id. Omit to use addressbook.default."`
	CardID       string   `json:"cardId" jsonschema:"Card id from list_contacts."`
	FullName     *string  `json:"fullName,omitempty" jsonschema:"Display name. An empty string clears it."`
	GivenName    *string  `json:"givenName,omitempty" jsonschema:"Given name."`
	FamilyName   *string  `json:"familyName,omitempty" jsonschema:"Family name."`
	Emails       []string `json:"emails,omitempty" jsonschema:"Email addresses. Replaces the card's email list. A work: or home: prefix sets the type."`
	Phones       []string `json:"phones,omitempty" jsonschema:"Phone numbers. Replaces the card's phone list. A work: or home: prefix sets the type."`
	Title        *string  `json:"title,omitempty" jsonschema:"Job title."`
	Organization *string  `json:"organization,omitempty" jsonschema:"Organization name."`
	Note         *string  `json:"note,omitempty" jsonschema:"Free-form note."`
	Birthday     *string  `json:"birthday,omitempty" jsonschema:"Birthday as YYYYMMDD."`
}

func listContactArgs(in listContactsInput) ([]string, error) {
	args, err := withAccount(in.Account, "card", "list")
	if err != nil {
		return nil, err
	}
	if in.Addressbook != "" {
		args, err = appendLine(args, "addressbook", in.Addressbook)
		if err != nil {
			return nil, err
		}
	}
	return appendPage(args, in.Page, in.PageSize, in.PageToken)
}

func updateContactArgs(in updateContactInput) ([]string, error) {
	if in.Emails != nil && len(in.Emails) == 0 {
		return nil, fmt.Errorf("emails replaces the list and needs at least one address")
	}
	if in.Phones != nil && len(in.Phones) == 0 {
		return nil, fmt.Errorf("phones replaces the list and needs at least one number")
	}
	changed := in.FullName != nil || in.GivenName != nil || in.FamilyName != nil ||
		len(in.Emails) > 0 || len(in.Phones) > 0 || in.Title != nil ||
		in.Organization != nil || in.Note != nil || in.Birthday != nil
	if !changed {
		return nil, fmt.Errorf("set at least one field to change")
	}
	args, err := withAccount(in.Account, "card", "update")
	if err != nil {
		return nil, err
	}
	if in.Addressbook != "" {
		args, err = appendLine(args, "addressbook", in.Addressbook)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendOptional(args, "full-name", in.FullName)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "given-name", in.GivenName)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "family-name", in.FamilyName)
	if err != nil {
		return nil, err
	}
	args, err = appendLines(args, "email", in.Emails)
	if err != nil {
		return nil, err
	}
	args, err = appendLines(args, "phone", in.Phones)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "title", in.Title)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "organization", in.Organization)
	if err != nil {
		return nil, err
	}
	args, err = appendOptionalText(args, "note", in.Note)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "birthday", in.Birthday)
	if err != nil {
		return nil, err
	}
	return appendPositional(args, in.CardID, "cardId")
}

func appendOptional(args []string, flag string, value *string) ([]string, error) {
	if value == nil {
		return args, nil
	}
	return appendLine(args, flag, *value)
}

func appendOptionalText(args []string, flag string, value *string) ([]string, error) {
	if value == nil {
		return args, nil
	}
	return appendEq(args, flag, *value)
}
