// Package gitlabhook receives GitLab merge request webhooks and keeps the
// project records the Automation CR page edits.
package gitlabhook

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultBase is the GitLab the Automation CR form starts from.
const DefaultBase = "https://gitlab.hellobike.cn"

// HookPath is the webhook on the remote MCP listener.
const HookPath = "/gitlab/hooks"

// Project is one GitLab project. Token and Secret are kept in the same
// file as the rest, mode 0600, and are never written to the log.
type Project struct {
	ID            string    `json:"id"`
	BaseURL       string    `json:"base_url"`
	Project       string    `json:"project"`
	Token         string    `json:"token,omitempty"`
	Secret        string    `json:"secret"`
	CodeReview    bool      `json:"code_review"`
	AutoTest      bool      `json:"auto_test"`
	AppID         string    `json:"app_id,omitempty"`
	RequiredFlows string    `json:"required_flows,omitempty"`
	Created       time.Time `json:"created"`
}

// Draft is what the form saves. An empty Token on update keeps the saved one.
type Draft struct {
	BaseURL       string
	Project       string
	Token         string
	CodeReview    bool
	AutoTest      bool
	AppID         string
	RequiredFlows string
}

// Run is one webhook handling, newest last in the file and newest first
// from Recent.
type Run struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	MRIID     int       `json:"mr_iid"`
	At        time.Time `json:"at"`
	Status    string    `json:"status"`
	Summary   string    `json:"summary"`
	ReportURL string    `json:"report_url,omitempty"`
}

type fileState struct {
	PublicBase string    `json:"public_base,omitempty"`
	Projects   []Project `json:"projects"`
	Seen       []string  `json:"seen,omitempty"`
	Runs       []Run     `json:"runs,omitempty"`
}

// Projects is the Automation CR file.
type Projects struct {
	mu   sync.Mutex
	path string
	file fileState
}

// Open reads path. A missing file is empty.
func Open(path string) (*Projects, error) {
	p := &Projects{path: path}
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &p.file); err != nil {
		return nil, fmt.Errorf("automation cr: %s: %w", path, err)
	}
	return p, nil
}

// List returns the projects, oldest first.
func (p *Projects) List() []Project {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Project(nil), p.file.Projects...)
}

// PublicBase is the origin GitLab can reach, without a path. Empty means
// the LAN address.
func (p *Projects) PublicBase() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.TrimSpace(p.file.PublicBase)
}

// SetPublicBase saves the origin. Empty uses the LAN address.
func (p *Projects) SetPublicBase(base string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.file.PublicBase = strings.TrimRight(strings.TrimSpace(base), "/")
	return p.save()
}

// Add creates a project and a webhook secret.
func (p *Projects) Add(d Draft) (Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	proj, err := cleanDraft(d, "")
	if err != nil {
		return Project{}, err
	}
	proj.ID = newID()
	proj.Secret = newSecret()
	proj.Created = time.Now().UTC()
	p.file.Projects = append(p.file.Projects, proj)
	return proj, p.save()
}

// Update replaces a project's fields. An empty token keeps the saved token.
func (p *Projects) Update(id string, d Draft) (Project, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(id)
	if i < 0 {
		return Project{}, fmt.Errorf("automation cr: no project %q", id)
	}
	old := p.file.Projects[i]
	proj, err := cleanDraft(d, old.Token)
	if err != nil {
		return Project{}, err
	}
	proj.ID, proj.Secret, proj.Created = old.ID, old.Secret, old.Created
	p.file.Projects[i] = proj
	return proj, p.save()
}

// Remove drops a project.
func (p *Projects) Remove(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(id)
	if i < 0 {
		return fmt.Errorf("automation cr: no project %q", id)
	}
	p.file.Projects = append(p.file.Projects[:i], p.file.Projects[i+1:]...)
	return p.save()
}

// RegenerateSecret replaces the webhook secret.
func (p *Projects) RegenerateSecret(id string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(id)
	if i < 0 {
		return "", fmt.Errorf("automation cr: no project %q", id)
	}
	p.file.Projects[i].Secret = newSecret()
	return p.file.Projects[i].Secret, p.save()
}

// BySecret returns the project whose webhook secret matches token.
func (p *Projects) BySecret(token string) (Project, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	token = strings.TrimSpace(token)
	if token == "" {
		return Project{}, false
	}
	b := []byte(token)
	for _, proj := range p.file.Projects {
		if subtle.ConstantTimeCompare(b, []byte(proj.Secret)) == 1 {
			return proj, true
		}
	}
	return Project{}, false
}

// Claim remembers key. The second claim of the same key is false, so a
// GitLab retry does not start another run.
func (p *Projects) Claim(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	for _, seen := range p.file.Seen {
		if seen == key {
			return false
		}
	}
	p.file.Seen = append(p.file.Seen, key)
	if len(p.file.Seen) > 200 {
		p.file.Seen = p.file.Seen[len(p.file.Seen)-200:]
	}
	_ = p.save()
	return true
}

// AddRun keeps a short history for the page.
func (p *Projects) AddRun(r Run) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.file.Runs = append(p.file.Runs, r)
	if len(p.file.Runs) > 40 {
		p.file.Runs = p.file.Runs[len(p.file.Runs)-40:]
	}
	_ = p.save()
}

// Recent returns runs, newest first.
func (p *Projects) Recent() []Run {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := append([]Run(nil), p.file.Runs...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (p *Projects) index(id string) int {
	for i, proj := range p.file.Projects {
		if proj.ID == id {
			return i
		}
	}
	return -1
}

func (p *Projects) save() error {
	if p.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(p.file, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

func cleanDraft(d Draft, keepToken string) (Project, error) {
	base := strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	if base == "" {
		base = DefaultBase
	}
	project := NormalizeProject(base, d.Project)
	if project == "" {
		return Project{}, errors.New("automation cr: a project needs a URL or path")
	}
	token := strings.TrimSpace(d.Token)
	if token == "" {
		token = keepToken
	}
	return Project{
		BaseURL: base, Project: project, Token: token,
		CodeReview: d.CodeReview, AutoTest: d.AutoTest,
		AppID: strings.TrimSpace(d.AppID), RequiredFlows: strings.TrimSpace(d.RequiredFlows),
	}, nil
}

// NormalizeProject returns path_with_namespace from a URL or a path.
func NormalizeProject(base, raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, ".git")
	if i := strings.Index(raw, "://"); i >= 0 {
		if slash := strings.Index(raw[i+3:], "/"); slash >= 0 {
			raw = raw[i+3+slash:]
		}
	}
	raw = strings.Trim(raw, "/")
	if i := strings.Index(raw, "/-/"); i >= 0 {
		raw = raw[:i]
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base != "" {
		if host := strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://"); host != "" {
			raw = strings.TrimPrefix(raw, host+"/")
		}
	}
	return strings.Trim(raw, "/")
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func newSecret() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// LANIPv4 is this computer's address on the LAN. en0 wins, then any other
// IPv4 that is not loopback or link-local.
func LANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, prefer := range []bool{true, false} {
		for _, ifi := range ifaces {
			if prefer != (ifi.Name == "en0") {
				continue
			}
			addrs, err := ifi.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				ip := addrIP(a)
				if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.To4() == nil {
					continue
				}
				if prefer {
					return ip.String()
				}
				if fallback == "" {
					fallback = ip.String()
				}
			}
		}
	}
	return fallback
}

func addrIP(a net.Addr) net.IP {
	switch v := a.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	default:
		return nil
	}
}

// Origin is the scheme and host GitLab can reach. publicBase wins. Otherwise
// the LAN address and the port of remoteAddr.
func Origin(publicBase, remoteAddr string) string {
	if b := strings.TrimRight(strings.TrimSpace(publicBase), "/"); b != "" {
		return b
	}
	_, port, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil || port == "" {
		port = "7465"
	}
	host := LANIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// WebhookURL is Origin plus HookPath.
func WebhookURL(publicBase, remoteAddr string) string {
	return Origin(publicBase, remoteAddr) + HookPath
}
