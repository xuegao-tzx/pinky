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
	ID            string `json:"id"`
	BaseURL       string `json:"base_url"`
	Project       string `json:"project"`
	Token         string `json:"token,omitempty"`
	Secret        string `json:"secret"`
	CodeReview    bool   `json:"code_review"`
	AutoTest      bool   `json:"auto_test"`
	AppID         string `json:"app_id,omitempty"`
	RequiredFlows string `json:"required_flows,omitempty"`
	// Devices are the phones that run this project's automated tests.
	// Empty means none were chosen.
	Devices []string  `json:"devices,omitempty"`
	Created time.Time `json:"created"`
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
	Devices       []string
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

// Instance is one GitLab: the address and the access token every project
// uses to read merge requests and post comments.
type Instance struct {
	BaseURL string `json:"base_url,omitempty"`
	Token   string `json:"token,omitempty"`
}

type fileState struct {
	PublicBase string    `json:"public_base,omitempty"`
	GitLab     Instance  `json:"gitlab,omitempty"`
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
	p.migrate()
	return p, nil
}

// migrate copies a GitLab address and token saved on a project (the
// 2026.1130 form asked for them on every project) onto the instance, once.
func (p *Projects) migrate() {
	g := &p.file.GitLab
	if strings.TrimSpace(g.BaseURL) != "" && strings.TrimSpace(g.Token) != "" {
		return
	}
	for _, proj := range p.file.Projects {
		if strings.TrimSpace(g.BaseURL) == "" {
			g.BaseURL = strings.TrimRight(strings.TrimSpace(proj.BaseURL), "/")
		}
		if strings.TrimSpace(g.Token) == "" {
			g.Token = strings.TrimSpace(proj.Token)
		}
	}
	if strings.TrimSpace(g.BaseURL) == "" && strings.TrimSpace(g.Token) == "" {
		return
	}
	_ = p.save()
}

// List returns the projects, oldest first. An empty address or token is
// the instance's, so a project does not keep its own copy.
func (p *Projects) List() []Project {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Project, len(p.file.Projects))
	for i, proj := range p.file.Projects {
		out[i] = p.fill(proj)
	}
	return out
}

// GitLab returns the instance address and whether an access token is saved.
// The token itself stays in the file.
func (p *Projects) GitLab() (base string, hasToken bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.file.GitLab.BaseURL, strings.TrimSpace(p.file.GitLab.Token) != ""
}

// SetGitLab saves the instance. An empty token keeps the one already saved.
func (p *Projects) SetGitLab(base, token string) error {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return errors.New("automation cr: GitLab needs an address")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	token = strings.TrimSpace(token)
	if token == "" {
		token = p.file.GitLab.Token
	}
	if token == "" {
		return errors.New("automation cr: GitLab needs an access token")
	}
	p.file.GitLab.BaseURL = base
	p.file.GitLab.Token = token
	return p.save()
}

// Ready reports whether a project can be added: the instance has an
// address and an access token.
func (p *Projects) Ready() bool {
	base, ok := p.GitLab()
	return ok && strings.TrimSpace(base) != ""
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
	proj, err := p.clean(d, Project{})
	if err != nil {
		return Project{}, err
	}
	proj.ID = newID()
	proj.Secret = newSecret()
	proj.Created = time.Now().UTC()
	p.file.Projects = append(p.file.Projects, proj)
	if err := p.save(); err != nil {
		return Project{}, err
	}
	return p.fill(proj), nil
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
	proj, err := p.clean(d, old)
	if err != nil {
		return Project{}, err
	}
	proj.ID, proj.Secret, proj.Created = old.ID, old.Secret, old.Created
	p.file.Projects[i] = proj
	if err := p.save(); err != nil {
		return Project{}, err
	}
	return p.fill(proj), nil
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

// SetDevices replaces the phones that run this project's automated tests.
// An empty list clears the choice. The GitLab address and token stay.
func (p *Projects) SetDevices(id string, devices []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.index(id)
	if i < 0 {
		return fmt.Errorf("automation cr: no project %q", id)
	}
	var keep []string
	seen := map[string]bool{}
	for _, id := range devices {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		keep = append(keep, id)
	}
	p.file.Projects[i].Devices = keep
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
			return p.fill(proj), true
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

// clean checks a draft. A draft with no address and no token uses the
// instance and does not copy the token onto the project. A draft that
// still carries them (older callers) keeps them on the project.
func (p *Projects) clean(d Draft, old Project) (Project, error) {
	base := strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	token := strings.TrimSpace(d.Token)
	inherit := base == "" && token == ""
	if inherit {
		if strings.TrimSpace(p.file.GitLab.BaseURL) == "" || strings.TrimSpace(p.file.GitLab.Token) == "" {
			return Project{}, errors.New("automation cr: configure GitLab before adding a project")
		}
	} else if base == "" {
		base = DefaultBase
	}
	normBase := base
	if normBase == "" {
		normBase = p.file.GitLab.BaseURL
	}
	project := NormalizeProject(normBase, d.Project)
	if project == "" {
		return Project{}, errors.New("automation cr: a project needs a URL or path")
	}
	if !inherit && token == "" {
		token = old.Token
	}
	devices := d.Devices
	if devices == nil {
		devices = append([]string(nil), old.Devices...)
	}
	return Project{
		BaseURL: base, Project: project, Token: token,
		CodeReview: d.CodeReview, AutoTest: d.AutoTest,
		AppID: strings.TrimSpace(d.AppID), RequiredFlows: strings.TrimSpace(d.RequiredFlows),
		Devices: devices,
	}, nil
}

// fill copies the instance address and token onto a project that does not
// keep its own. The stored record is unchanged.
func (p *Projects) fill(proj Project) Project {
	if strings.TrimSpace(proj.BaseURL) == "" {
		proj.BaseURL = p.file.GitLab.BaseURL
	}
	if strings.TrimSpace(proj.Token) == "" {
		proj.Token = p.file.GitLab.Token
	}
	return proj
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
