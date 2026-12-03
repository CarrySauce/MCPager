package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// sendAttachment is one file on send_email.
//
// A JSON string, or an object with path, is a file already on this server.
// The chat case does not have a path. It sends the same fields read_email
// returns: filename, mime, and base64 data. mimeType and data are the SDK
// image fields, and mimeType plus blob are the SDK embedded-resource fields.
// ImageContent and EmbeddedResource cannot be the argument type: the image
// struct has no JSON tags, and a []byte schema is an array of integers, so a
// base64 string would be rejected before it is decoded.
type sendAttachment struct {
	Path     string `json:"path,omitempty" jsonschema:"Path of a file already on this server. Omit when the file bytes are passed."`
	Filename string `json:"filename,omitempty" jsonschema:"File name. The same field read_email returns."`
	Name     string `json:"name,omitempty" jsonschema:"File name when filename is unset."`
	MIME     string `json:"mime,omitempty" jsonschema:"Media type. The same field read_email returns."`
	MIMEType string `json:"mimeType,omitempty" jsonschema:"Media type when mime is unset."`
	Data     string `json:"data,omitempty" jsonschema:"Base64 file bytes. The same field read_email returns."`
	Blob     string `json:"blob,omitempty" jsonschema:"Base64 file bytes when data is unset."`
	URI      string `json:"uri,omitempty" jsonschema:"File name taken from the end of this value when no name is set."`

	raw    []byte
	hasRaw bool
}

// UnmarshalJSON accepts a server path string, the read_email attachment
// object, an image or audio object, or an embedded resource.
func (a *sendAttachment) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return fmt.Errorf("attachments entry is empty")
	}
	if raw[0] == '"' {
		return json.Unmarshal(raw, &a.Path)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return fmt.Errorf("attachments: %w", err)
	}
	kind, err := jsonString(obj["type"])
	if err != nil {
		return err
	}
	if res := obj["resource"]; kind == "resource" && len(bytes.TrimSpace(res)) > 0 && !bytes.Equal(bytes.TrimSpace(res), []byte("null")) {
		return a.fromResource(res)
	}
	a.Path, err = jsonString(obj["path"])
	if err != nil {
		return err
	}
	a.Filename, err = jsonString(obj["filename"])
	if err != nil {
		return err
	}
	a.Name, err = jsonString(obj["name"])
	if err != nil {
		return err
	}
	a.MIME, err = jsonString(obj["mime"])
	if err != nil {
		return err
	}
	a.MIMEType, err = jsonString(obj["mimeType"])
	if err != nil {
		return err
	}
	a.Data, err = jsonString(obj["data"])
	if err != nil {
		return err
	}
	a.Blob, err = jsonString(obj["blob"])
	if err != nil {
		return err
	}
	a.URI, err = jsonString(obj["uri"])
	if err != nil {
		return err
	}
	return nil
}

// fromResource reads an SDK embedded resource. Blob is base64. Text is used
// when the resource has no blob.
func (a *sendAttachment) fromResource(raw json.RawMessage) error {
	var rc mcp.ResourceContents
	if err := json.Unmarshal(raw, &rc); err != nil {
		return fmt.Errorf("attachments: %w", err)
	}
	a.URI = rc.URI
	a.MIMEType = rc.MIMEType
	if len(rc.Blob) > 0 {
		a.raw = append([]byte(nil), rc.Blob...)
		a.hasRaw = true
		return nil
	}
	if rc.Text != "" {
		a.raw = []byte(rc.Text)
		a.hasRaw = true
		if a.MIMEType == "" {
			a.MIMEType = "text/plain"
		}
	}
	return nil
}

func jsonString(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("attachments: %w", err)
	}
	return s, nil
}

// sendEmailSchema is the inferred send_email schema, with each attachment
// allowed to be a path string or an object. Extra object fields are kept so
// a read_email attachment, which also carries id and size, still validates.
func sendEmailSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[sendEmailInput](nil)
	if err != nil {
		panic(err)
	}
	prop := schema.Properties["attachments"]
	if prop == nil || prop.Items == nil {
		panic("send_email attachments schema missing")
	}
	objectSchema := prop.Items
	objectSchema.AdditionalProperties = &jsonschema.Schema{}
	for _, key := range []string{"path", "filename", "name", "mime", "mimeType", "data", "blob", "uri"} {
		field := objectSchema.Properties[key]
		if field == nil {
			continue
		}
		field.Type = ""
		field.Types = []string{"null", "string"}
	}
	prop.Items = &jsonschema.Schema{
		AnyOf: []*jsonschema.Schema{
			{Type: "string"},
			objectSchema,
		},
	}
	return schema
}

func (a sendAttachment) mediaType() string {
	if strings.TrimSpace(a.MIME) != "" {
		return strings.TrimSpace(a.MIME)
	}
	return strings.TrimSpace(a.MIMEType)
}

func (a sendAttachment) displayName() string {
	if name := strings.TrimSpace(a.Filename); name != "" {
		return name
	}
	if name := strings.TrimSpace(a.Name); name != "" {
		return name
	}
	uri := strings.TrimSpace(a.URI)
	if uri == "" {
		return ""
	}
	uri = strings.TrimPrefix(uri, "file://")
	return filepath.Base(strings.ReplaceAll(uri, "\\", "/"))
}

func (a sendAttachment) fileBytes() ([]byte, bool, error) {
	if a.hasRaw {
		return a.raw, true, nil
	}
	if a.Data != "" && a.Blob != "" {
		return nil, true, fmt.Errorf("attachments set data and blob")
	}
	encoded := a.Data
	if encoded == "" {
		encoded = a.Blob
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, false, nil
	}
	decoded, err := decode64(encoded)
	if err != nil {
		return nil, true, err
	}
	return decoded, true, nil
}

func decode64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		default:
			return r
		}
	}, s)
	if s == "" {
		return nil, fmt.Errorf("attachments data is empty")
	}
	if decoded, err := base64.StdEncoding.DecodeString(s); err == nil {
		return decoded, nil
	}
	decoded, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("attachments data is not base64")
	}
	return decoded, nil
}

// materializeAttachments returns a path the mail command can attach for
// each item. Byte files are written under a temp directory. cleanup removes
// that directory and leaves a path that was already on the server in place.
func materializeAttachments(items []sendAttachment) ([]string, func(), error) {
	noop := func() {}
	if len(items) == 0 {
		return nil, noop, nil
	}
	var dir string
	cleanup := func() {
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
	}
	fail := func(err error) ([]string, func(), error) {
		cleanup()
		return nil, noop, err
	}
	paths := make([]string, 0, len(items))
	used := map[string]int{}
	for _, item := range items {
		path, err := materializeOne(item, &dir, used)
		if err != nil {
			return fail(err)
		}
		paths = append(paths, path)
	}
	if dir == "" {
		return paths, noop, nil
	}
	return paths, cleanup, nil
}

func materializeOne(item sendAttachment, dir *string, used map[string]int) (string, error) {
	body, hasBody, err := item.fileBytes()
	if err != nil {
		return "", err
	}
	if item.Path != "" && hasBody {
		return "", fmt.Errorf("attachments set path and file bytes")
	}
	if item.Path != "" {
		return readableFile(item.Path)
	}
	if !hasBody {
		return "", fmt.Errorf("attachments entry has no file")
	}
	name, err := attachmentName(item.displayName(), item.mediaType())
	if err != nil {
		return "", err
	}
	name = uniqueName(used, name)
	if err := ensureAttachDir(dir); err != nil {
		return "", err
	}
	path := filepath.Join(*dir, name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func readableFile(path string) (string, error) {
	if err := oneLine("attachments", path); err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("attachments path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("attachments: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("attachments: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("attachments path is not a file")
	}
	return abs, nil
}

func ensureAttachDir(dir *string) error {
	if *dir != "" {
		return nil
	}
	created, err := os.MkdirTemp("", "mcpager-attach-")
	if err != nil {
		return err
	}
	*dir = created
	return nil
}

func attachmentName(raw, mime string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = "attachment"
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(strings.TrimLeft(name, "."))
	if name == "" || name == "." || name == ".." {
		name = "attachment"
	}
	if err := oneLine("filename", name); err != nil {
		return "", err
	}
	if filepath.Ext(name) == "" {
		if ext := mimeExt(mime); ext != "" {
			name += ext
		}
	}
	return name, nil
}

func uniqueName(used map[string]int, name string) string {
	if used[name] == 0 {
		used[name] = 1
		return name
	}
	used[name]++
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return fmt.Sprintf("%s-%d%s", stem, used[name], ext)
}

func mimeExt(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	switch mime {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/heic":
		return ".heic"
	case "application/pdf":
		return ".pdf"
	case "text/plain":
		return ".txt"
	default:
		return ""
	}
}
