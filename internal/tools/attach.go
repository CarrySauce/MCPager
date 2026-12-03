package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxAttachmentDownload is how many bytes of one http(s) attachment are kept.
const maxAttachmentDownload = 32 << 20

// sendAttachment is one file on send_email.
//
// This server is remote, so a client file is not on its disk. The chat case
// sends filename, mime, and base64 data, the same fields read_email returns.
// mimeType and data are the SDK image fields. mimeType and blob are the SDK
// embedded-resource fields. url is an http or https address the server
// downloads. A path is refused.
//
// ImageContent cannot be the argument type: it has no JSON tags, and a
// []byte schema is an array of integers, so a base64 string would be rejected
// before it is decoded.
type sendAttachment struct {
	Filename string `json:"filename,omitempty" jsonschema:"File name. The same field read_email returns."`
	Name     string `json:"name,omitempty" jsonschema:"File name when filename is unset."`
	MIME     string `json:"mime,omitempty" jsonschema:"Media type. The same field read_email returns."`
	MIMEType string `json:"mimeType,omitempty" jsonschema:"Media type when mime is unset."`
	Data     string `json:"data,omitempty" jsonschema:"Base64 file bytes. The same field read_email returns."`
	Blob     string `json:"blob,omitempty" jsonschema:"Base64 file bytes when data is unset."`
	URI      string `json:"uri,omitempty" jsonschema:"File name taken from the end of this value when no name is set."`
	URL      string `json:"url,omitempty" jsonschema:"http or https address of a file to download and attach."`

	raw    []byte
	hasRaw bool
}

// UnmarshalJSON accepts the read_email attachment object, an image or audio
// object, an embedded resource, or an object with url. A string is a server
// path, which this remote server refuses.
func (a *sendAttachment) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return fmt.Errorf("attachments entry is empty")
	}
	if raw[0] == '"' {
		return fmt.Errorf("attachments path is not accepted")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return fmt.Errorf("attachments: %w", err)
	}
	if pathRaw := bytes.TrimSpace(obj["path"]); len(pathRaw) > 0 && !bytes.Equal(pathRaw, []byte("null")) {
		return fmt.Errorf("attachments path is not accepted")
	}
	kind, err := jsonString(obj["type"])
	if err != nil {
		return err
	}
	if res := obj["resource"]; kind == "resource" && len(bytes.TrimSpace(res)) > 0 && !bytes.Equal(bytes.TrimSpace(res), []byte("null")) {
		return a.fromResource(res)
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
	a.URL, err = jsonString(obj["url"])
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

// sendEmailSchema is the inferred send_email schema. Extra object fields stay
// allowed so a read_email attachment, which also carries id and size, still
// validates. filename, mime, and data may be null on that object.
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
	for _, key := range []string{"filename", "name", "mime", "mimeType", "data", "blob", "uri", "url"} {
		field := objectSchema.Properties[key]
		if field == nil {
			continue
		}
		field.Type = ""
		field.Types = []string{"null", "string"}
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
// each item. Chat bytes and downloaded URL bytes are written under one temp
// directory. cleanup removes that directory.
func materializeAttachments(ctx context.Context, items []sendAttachment) ([]string, func(), error) {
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
		path, err := materializeOne(ctx, item, &dir, used)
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

func materializeOne(ctx context.Context, item sendAttachment, dir *string, used map[string]int) (string, error) {
	body, hasBody, err := item.fileBytes()
	if err != nil {
		return "", err
	}
	if item.URL != "" && hasBody {
		return "", fmt.Errorf("attachments set url and file bytes")
	}
	if item.URL != "" {
		fetched, fetchedMIME, err := downloadAttachment(ctx, item.URL)
		if err != nil {
			return "", err
		}
		body = fetched
		hasBody = true
		if item.mediaType() == "" {
			item.MIME = fetchedMIME
		}
		if item.displayName() == "" {
			item.Filename = urlBase(item.URL)
		}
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

// downloadAttachment GETs an http or https URL. It never sends the MCP
// bearer. A redirect that is not http or https, including a local file, is
// refused, and Authorization is stripped on every hop.
func downloadAttachment(ctx context.Context, raw string) ([]byte, string, error) {
	if err := oneLine("url", raw); err != nil {
		return nil, "", err
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !httpScheme(parsed) || parsed.Host == "" {
		return nil, "", fmt.Errorf("attachments url must be http or https")
	}
	if err := attachmentHostAllowed(ctx, parsed.Hostname()); err != nil {
		return nil, "", err
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext: dialPublicAttachment,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("attachments url redirected too many times")
			}
			if !httpScheme(req.URL) || req.URL.Host == "" {
				return fmt.Errorf("attachments url redirect is not http or https")
			}
			if err := attachmentHostAllowed(req.Context(), req.URL.Hostname()); err != nil {
				return err
			}
			req.Header.Del("Authorization")
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", fmt.Errorf("attachments url: %w", err)
	}
	req.Header.Del("Authorization")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("attachments url: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("attachments url returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachmentDownload+1))
	if err != nil {
		return nil, "", fmt.Errorf("attachments url: %w", err)
	}
	if len(body) > maxAttachmentDownload {
		return nil, "", fmt.Errorf("attachments url is larger than %d bytes", maxAttachmentDownload)
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return body, mediaType, nil
}

// attachmentHostAllowed refuses addresses that are not globally routable.
// That includes loopback, RFC 1918, link-local (including 169.254.169.254),
// multicast, the unspecified address, the rest of 0.0.0.0/8, and RFC 6598
// shared space 100.64.0.0/10. Every resolved address must pass, so one
// non-public answer blocks the name. The check runs before a download.
func attachmentHostAllowed(ctx context.Context, host string) error {
	ips, err := lookupAttachmentIPs(ctx, host)
	if err != nil {
		return fmt.Errorf("attachments url: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("attachments url host is not public")
	}
	for _, ip := range ips {
		if !publicAttachmentIP(ip) {
			return fmt.Errorf("attachments url host is not public")
		}
	}
	return nil
}

func lookupAttachmentIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(host, ".")
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if addr.IP != nil {
			ips = append(ips, addr.IP)
		}
	}
	return ips, nil
}

func publicAttachmentIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	// To4 covers IPv4 and IPv4-mapped IPv6. IsPrivate is RFC 1918 only, and
	// IsUnspecified is only 0.0.0.0, so these two ranges are checked here.
	if ip4 := ip.To4(); ip4 != nil {
		// 0.0.0.0/8, "this network" (RFC 1122).
		if ip4[0] == 0 {
			return false
		}
		// 100.64.0.0/10, shared address space (RFC 6598), including
		// 100.100.100.200.
		if ip4[0] == 100 && ip4[1]&0xc0 == 64 {
			return false
		}
	}
	return !ip.IsLoopback() &&
		!ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsInterfaceLocalMulticast() &&
		!ip.IsMulticast() &&
		!ip.IsUnspecified()
}

// dialPublicAttachment connects only to addresses that were public at dial
// time. A name that resolves to a private address is not followed.
func dialPublicAttachment(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := lookupAttachmentIPs(ctx, host)
	if err != nil {
		return nil, err
	}
	public := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if !publicAttachmentIP(ip) {
			return nil, fmt.Errorf("attachments url host is not public")
		}
		public = append(public, ip)
	}
	if len(public) == 0 {
		return nil, fmt.Errorf("attachments url host is not public")
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var last error
	for _, ip := range public {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

func httpScheme(u *url.URL) bool {
	if u == nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func urlBase(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path == "" || parsed.Path == "/" {
		return ""
	}
	base := path.Base(parsed.Path)
	if base == "." || base == "/" || base == ".." {
		return ""
	}
	return base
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
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(strings.TrimLeft(name, "."))
	if name == "" || name == "." || name == ".." || name == "/" {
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

// uniqueName returns a temp name that is not already reserved, including
// names this function itself generated. used records every returned name.
func uniqueName(used map[string]int, name string) string {
	if _, ok := used[name]; !ok {
		used[name] = 1
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d%s", stem, n, ext)
		if _, ok := used[candidate]; ok {
			continue
		}
		used[candidate] = 1
		return candidate
	}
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
