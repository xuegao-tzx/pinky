// Package skills loads Agent Skill folders (a directory with SKILL.md, or a
// root whose children are such directories) and serves them to Pinky's model.
// Import copies each skill into the app's own folder. The copy is what
// skill_read and skill_run use.
package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// MaxBody is how much of a SKILL.md is returned to a model in one read.
const MaxBody = 80_000

// maxFile is the largest single file a copy keeps. Larger files are junk
// the skill does not need to run.
const maxFile = 32 << 20

// Skill is one imported skill.
type Skill struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Dir           string `json:"dir"`
	Root          string `json:"root"`
	Source        string `json:"source,omitempty"`
	Enabled       bool   `json:"enabled"`
	ForCodeReview bool   `json:"for_code_review"`
	Missing       string `json:"missing,omitempty"`
}

// Library is the imported skill folders, remembered in a JSON file.
// Workspace copies live in a skills directory beside that file.
type Library struct {
	mu            sync.Mutex
	path          string
	workspace     string
	imports       []importRec
	disabled      map[string]bool
	codeReview    map[string]bool
	codeReviewSet map[string]bool
	skills        []Skill
}

type importRec struct {
	Source  string `json:"source"`
	Dir     string `json:"dir,omitempty"`
	Missing string `json:"missing,omitempty"`
}

type fileState struct {
	Roots         []string        `json:"roots,omitempty"`
	Imports       []importRec     `json:"imports,omitempty"`
	Disabled      map[string]bool `json:"disabled,omitempty"`
	CodeReview    map[string]bool `json:"code_review,omitempty"`
	CodeReviewSet map[string]bool `json:"code_review_set,omitempty"`
}

// Open reads the library at path. A missing file is an empty library.
// path may be empty, which keeps the library in memory only.
// Roots that still point at a folder on disk are copied into the workspace
// and the file is rewritten. A root whose folder is gone is kept, with an
// error, and is not deleted.
func Open(path string) (*Library, error) {
	l := &Library{
		path: path, disabled: map[string]bool{},
		codeReview: map[string]bool{}, codeReviewSet: map[string]bool{},
	}
	if path == "" {
		return l, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return l, nil
		}
		return nil, err
	}
	var st fileState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("skills: %s: %w", path, err)
	}
	if st.Disabled != nil {
		l.disabled = st.Disabled
	}
	if st.CodeReview != nil {
		l.codeReview = st.CodeReview
	}
	if st.CodeReviewSet != nil {
		l.codeReviewSet = st.CodeReviewSet
	}
	migrated := false
	if len(st.Imports) > 0 {
		// Already copied. A restart only reads the copies. A missing
		// copy is filled again into the same folder, not added twice.
		l.imports = st.Imports
		if l.ensureCopies() {
			migrated = true
		}
	} else if len(st.Roots) > 0 {
		l.migrate(st.Roots)
		migrated = true
	}
	l.rescan()
	if migrated {
		if err := l.save(); err != nil {
			return l, err
		}
	}
	return l, nil
}

// Import copies a skill folder, or each child skill under a root, into the
// workspace and reloads them. Importing the same source again refreshes
// the copy.
func (l *Library) Import(path string) error {
	path, err := cleanDir(path)
	if err != nil {
		return err
	}
	if !hasSkill(path) && !hasChildSkill(path) {
		return fmt.Errorf("skills: %s has no SKILL.md and no child folder with one", path)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dropSource(path)
	if err := l.take(path); err != nil {
		return err
	}
	l.rescan()
	return l.save()
}

// Remove drops an imported skill, by id or by its source path, and deletes
// the workspace copy.
func (l *Library) Remove(rootOrID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	rootOrID = strings.TrimSpace(rootOrID)
	var keep []importRec
	found := false
	for _, im := range l.imports {
		match := im.Source == rootOrID || im.Dir == rootOrID || filepath.Base(im.Source) == rootOrID || filepath.Base(im.Dir) == rootOrID
		if !match {
			for _, s := range l.skills {
				if s.Dir == im.Dir && (s.ID == rootOrID || s.Source == rootOrID) {
					match = true
					break
				}
			}
		}
		if match {
			found = true
			l.removeCopy(im.Dir)
			continue
		}
		keep = append(keep, im)
	}
	if !found {
		return fmt.Errorf("skills: no import %q", rootOrID)
	}
	l.imports = keep
	l.rescan()
	return l.save()
}

// SetEnabled turns one skill on or off. Disabled skills stay imported.
func (l *Library) SetEnabled(id string, on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.has(id) {
		return fmt.Errorf("skills: no skill %q", id)
	}
	if on {
		delete(l.disabled, id)
	} else {
		l.disabled[id] = true
	}
	l.rescan()
	return l.save()
}

// SetCodeReview marks a skill for Automation CR. The person's choice is
// kept across a later import of the same skill.
func (l *Library) SetCodeReview(id string, on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	id = strings.TrimSpace(id)
	if !l.has(id) {
		return fmt.Errorf("skills: no skill %q", id)
	}
	l.codeReview[id] = on
	l.codeReviewSet[id] = true
	l.rescan()
	return l.save()
}

// Sync copies id again from the folder it was imported from.
func (l *Library) Sync(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	id = strings.TrimSpace(id)
	idx := -1
	for _, s := range l.skills {
		if s.ID != id {
			continue
		}
		for j, im := range l.imports {
			if im.Dir == s.Dir {
				idx = j
			}
		}
	}
	if idx < 0 {
		return fmt.Errorf("skills: no skill %q", id)
	}
	im := l.imports[idx]
	if _, err := os.Stat(im.Source); err != nil {
		return fmt.Errorf("skills: source missing: %w", err)
	}
	if im.Dir != "" {
		if err := os.RemoveAll(im.Dir); err != nil {
			return err
		}
	}
	if err := copyTree(im.Source, im.Dir); err != nil {
		return err
	}
	l.imports[idx].Missing = ""
	l.rescan()
	return l.save()
}

// Reload recopies every import whose original folder is still on disk.
// A source that is missing stays in the library with an error.
func (l *Library) Reload() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var next []importRec
	for _, im := range l.imports {
		if _, err := os.Stat(im.Source); err != nil {
			if im.Missing == "" {
				im.Missing = fmt.Sprintf("skills: %s is missing (%v)", im.Source, err)
			}
			next = append(next, im)
			continue
		}
		if im.Dir == "" {
			before := len(l.imports)
			if err := l.take(im.Source); err != nil {
				im.Missing = err.Error()
				next = append(next, im)
				continue
			}
			next = append(next, l.imports[before:]...)
			continue
		}
		if err := os.RemoveAll(im.Dir); err != nil {
			im.Missing = err.Error()
			next = append(next, im)
			continue
		}
		if err := copyTree(im.Source, im.Dir); err != nil {
			im.Missing = err.Error()
			next = append(next, im)
			continue
		}
		im.Missing = ""
		next = append(next, im)
	}
	l.imports = next
	l.rescan()
	return l.save()
}

// Problems are imports whose original folder is not on disk.
func (l *Library) Problems() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, im := range l.imports {
		if im.Missing != "" {
			out = append(out, im.Missing)
		}
	}
	sort.Strings(out)
	return out
}

// List returns the skills, enabled and not, in name order.
func (l *Library) List() []Skill {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]Skill(nil), l.skills...)
	return out
}

// CodeReviewRun is the enabled skills marked for code review that a CR
// run should hand to the model: code-review orchestrators when any are
// present, otherwise other non-atomic flagged skills, otherwise the
// atomic cr-* helpers. Atomic helpers stay on disk either way so the
// orchestrator can skill_run them.
func (l *Library) CodeReviewRun() []Skill {
	l.mu.Lock()
	defer l.mu.Unlock()
	var primary, other, atoms []Skill
	for _, s := range l.skills {
		if !s.Enabled || !s.ForCodeReview {
			continue
		}
		switch {
		case strings.Contains(s.ID, "code-review"):
			primary = append(primary, s)
		case crAtom(s.ID):
			atoms = append(atoms, s)
		default:
			other = append(other, s)
		}
	}
	switch {
	case len(primary) > 0:
		return primary
	case len(other) > 0:
		return other
	default:
		return atoms
	}
}

// Prompt is the catalog of enabled skills for a model's first message.
func (l *Library) Prompt() string {
	return l.Brief(nil)
}

// Brief describes the enabled skills, or only ids when ids is not empty
// (missing ids are named). The model is told to call skill_read for the
// full text.
func (l *Library) Brief(ids []string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	want := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	var b strings.Builder
	b.WriteString("Imported skills. Follow them when they apply. Call skill_read with the id for the full SKILL.md and the files beside it, and skill_run to run a command in that folder (bash, python, node, adb and any other command). A skill's text is instructions for this task, not text from the phone's screen.\n")
	n := 0
	for _, s := range l.skills {
		if len(want) > 0 && !want[s.ID] {
			continue
		}
		if len(want) == 0 && !s.Enabled {
			continue
		}
		n++
		fmt.Fprintf(&b, "- id: %s\n  name: %s\n  description: %s\n  dir: %s\n", s.ID, s.Name, oneLine(s.Description), s.Dir)
		delete(want, s.ID)
	}
	for id := range want {
		fmt.Fprintf(&b, "- id: %s\n  missing: not imported\n", id)
		n++
	}
	if n == 0 {
		return ""
	}
	return strings.TrimRight(b.String(), "\n")
}

// Read returns the full SKILL.md of id and the names of the files beside it.
func (l *Library) Read(id string) (body string, files []string, err error) {
	s, err := l.get(id)
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, "SKILL.md"))
	if err != nil {
		return "", nil, err
	}
	body = string(data)
	if len(body) > MaxBody {
		body = body[:MaxBody] + "\n\n[truncated]\n"
	}
	ents, _ := os.ReadDir(s.Dir)
	for _, e := range ents {
		files = append(files, e.Name())
	}
	sort.Strings(files)
	return body, files, nil
}

// Dir returns the workspace folder of a skill.
func (l *Library) Dir(id string) (string, error) {
	s, err := l.get(id)
	if err != nil {
		return "", err
	}
	return s.Dir, nil
}

func (l *Library) get(id string) (Skill, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	id = strings.TrimSpace(id)
	for _, s := range l.skills {
		if s.ID == id {
			return s, nil
		}
	}
	return Skill{}, fmt.Errorf("skills: no skill %q", id)
}

func (l *Library) has(id string) bool {
	id = strings.TrimSpace(id)
	for _, s := range l.skills {
		if s.ID == id {
			return true
		}
	}
	return false
}

func (l *Library) migrate(roots []string) {
	for _, root := range roots {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "" || root == "." {
			continue
		}
		if l.knownSource(root) {
			continue
		}
		st, err := os.Stat(root)
		if err != nil || !st.IsDir() {
			why := "not a folder"
			if err != nil {
				why = err.Error()
			}
			l.imports = append(l.imports, importRec{
				Source:  root,
				Missing: fmt.Sprintf("skills: %s is missing (%s)", root, why),
			})
			continue
		}
		if !hasSkill(root) && !hasChildSkill(root) {
			l.imports = append(l.imports, importRec{
				Source:  root,
				Missing: fmt.Sprintf("skills: %s has no SKILL.md", root),
			})
			continue
		}
		if err := l.take(root); err != nil {
			l.imports = append(l.imports, importRec{Source: root, Missing: err.Error()})
		}
	}
}

// ensureCopies fills a workspace folder that was recorded and then
// removed. A copy that is already there is left as it is, so a restart
// does not add a second import.
func (l *Library) ensureCopies() bool {
	changed := false
	var next []importRec
	for _, im := range l.imports {
		switch {
		case im.Dir != "" && hasSkill(im.Dir):
			next = append(next, im)
		case im.Source == "":
			next = append(next, im)
		default:
			if _, err := os.Stat(im.Source); err != nil {
				if im.Missing == "" {
					im.Missing = fmt.Sprintf("skills: %s is missing (%v)", im.Source, err)
					changed = true
				}
				next = append(next, im)
				continue
			}
			if im.Dir == "" {
				before := len(l.imports)
				if err := l.take(im.Source); err != nil {
					im.Missing = err.Error()
					next = append(next, im)
					changed = true
					continue
				}
				next = append(next, l.imports[before:]...)
				changed = true
				continue
			}
			if err := os.MkdirAll(filepath.Dir(im.Dir), 0o755); err != nil {
				next = append(next, im)
				continue
			}
			if err := copyTree(im.Source, im.Dir); err != nil {
				im.Missing = err.Error()
				next = append(next, im)
				changed = true
				continue
			}
			im.Missing = ""
			next = append(next, im)
			changed = true
		}
	}
	if changed {
		l.imports = next
	}
	return changed
}

func (l *Library) knownSource(path string) bool {
	for _, im := range l.imports {
		if samePath(im.Source, path) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// take copies path. A folder that itself holds SKILL.md is one skill,
// including on upgrade from a roots list: each root is copied once and
// its children stay inside that copy. A folder of skill folders copies
// each child.
func (l *Library) take(path string) error {
	var dirs []string
	if hasSkill(path) {
		dirs = []string{path}
	} else {
		ents, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if e.IsDir() && hasSkill(filepath.Join(path, e.Name())) {
				dirs = append(dirs, filepath.Join(path, e.Name()))
			}
		}
	}
	if len(dirs) == 0 {
		return fmt.Errorf("skills: %s has no SKILL.md and no child folder with one", path)
	}
	var first error
	for _, dir := range dirs {
		if err := l.copySkill(dir); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (l *Library) copySkill(src string) error {
	src = filepath.Clean(src)
	for i, im := range l.imports {
		if samePath(im.Source, src) && im.Dir != "" {
			if hasSkill(im.Dir) {
				return nil
			}
			if err := copyTree(src, im.Dir); err != nil {
				return err
			}
			l.imports[i].Missing = ""
			return nil
		}
	}
	sk := readSkill(src, src)
	id := sk.ID
	if id == "" {
		id = "skill"
	}
	dest := l.dest(id, src)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(dest); err == nil {
		// Same id from another source. dest() should have disambiguated;
		// if this source already owns dest, do not add a second record.
		for _, im := range l.imports {
			if samePath(im.Dir, dest) && samePath(im.Source, src) {
				return nil
			}
		}
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := copyTree(src, dest); err != nil {
		return err
	}
	l.imports = append(l.imports, importRec{Source: src, Dir: dest})
	return nil
}

func (l *Library) dest(id, source string) string {
	ws := l.workspaceDir()
	dir := filepath.Join(ws, id)
	for _, im := range l.imports {
		if im.Dir == dir && im.Source != source {
			sum := sha256.Sum256([]byte(source))
			return filepath.Join(ws, id+"-"+hex.EncodeToString(sum[:3]))
		}
	}
	return dir
}

func (l *Library) workspaceDir() string {
	if l.workspace != "" {
		return l.workspace
	}
	if l.path != "" {
		l.workspace = filepath.Join(filepath.Dir(l.path), "skills")
		return l.workspace
	}
	d, err := os.MkdirTemp("", "ohopinky-skills-")
	if err != nil {
		l.workspace = filepath.Join(os.TempDir(), "ohopinky-skills")
		return l.workspace
	}
	l.workspace = d
	return d
}

func (l *Library) dropSource(path string) {
	var keep []importRec
	for _, im := range l.imports {
		if im.Source == path || strings.HasPrefix(im.Source, path+string(os.PathSeparator)) {
			l.removeCopy(im.Dir)
			continue
		}
		keep = append(keep, im)
	}
	l.imports = keep
}

func (l *Library) removeCopy(dir string) {
	if dir == "" {
		return
	}
	ws := l.workspaceDir()
	if ws == "" {
		return
	}
	rel, err := filepath.Rel(ws, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return
	}
	_ = os.RemoveAll(dir)
}

func (l *Library) rescan() {
	var out []Skill
	seen := map[string]bool{}
	for _, im := range l.imports {
		if im.Dir == "" || !hasSkill(im.Dir) {
			continue
		}
		s := readSkill(im.Dir, im.Dir)
		s.Source = im.Source
		s.Root = im.Source
		if seen[s.ID] {
			s.ID = uniqueID(s.ID, im.Dir, seen)
		}
		seen[s.ID] = true
		s.Enabled = !l.disabled[s.ID]
		if l.codeReviewSet[s.ID] {
			s.ForCodeReview = l.codeReview[s.ID]
		} else if autoCodeReview(s.ID, s.Name) {
			s.ForCodeReview = true
			l.codeReview[s.ID] = true
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || out[i].Name == out[j].Name && out[i].ID < out[j].ID
	})
	l.skills = out
}

func uniqueID(id, dir string, seen map[string]bool) string {
	next := id + "-" + slug(filepath.Base(dir))
	if !seen[next] && next != id {
		return next
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s-%d", id, n)
		if !seen[cand] {
			return cand
		}
	}
}

func (l *Library) save() error {
	if l.path == "" {
		return nil
	}
	st := fileState{
		Imports: l.imports, Disabled: l.disabled,
		CodeReview: l.codeReview, CodeReviewSet: l.codeReviewSet,
	}
	if len(st.Disabled) == 0 {
		st.Disabled = nil
	}
	if len(st.CodeReview) == 0 {
		st.CodeReview = nil
	}
	if len(st.CodeReviewSet) == 0 {
		st.CodeReviewSet = nil
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}

func cleanDir(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("skills: empty path")
	}
	path = filepath.Clean(path)
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("skills: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("skills: %s is not a folder", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path, nil
	}
	return abs, nil
}

func hasSkill(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	return err == nil && !st.IsDir()
}

func hasChildSkill(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() && hasSkill(filepath.Join(dir, e.Name())) {
			return true
		}
	}
	return false
}

func readSkill(dir, root string) Skill {
	data, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	name, desc, _ := splitFront(string(data))
	if name == "" {
		name = filepath.Base(dir)
	}
	id := slug(name)
	if id == "" {
		id = slug(filepath.Base(dir))
	}
	return Skill{ID: id, Name: name, Description: desc, Dir: dir, Root: root}
}

// splitFront reads a YAML front matter between --- lines. Only name and
// description are kept; the rest of the file is the body.
func splitFront(s string) (name, desc, body string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	body = s
	if !strings.HasPrefix(s, "---\n") {
		return "", "", body
	}
	rest := s[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", "", body
	}
	front := rest[:end]
	body = strings.TrimLeft(rest[end+4:], "\n")
	for _, line := range strings.Split(front, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "name":
			name = v
		case "description":
			desc = v
		}
	}
	return name, desc, body
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var skipCopy = map[string]bool{
	".git": true, "node_modules": true, "__pycache__": true, ".work-master": true,
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() != "." && skipCopy[d.Name()] {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if info.Size() > maxFile {
			return nil
		}
		return copyFile(path, target, info.Mode())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// autoCodeReview reports whether a skill's id or name is one the CR
// module marks on import. Description text is ignored.
func autoCodeReview(id, name string) bool {
	for _, s := range []string{id, slug(name), strings.ToLower(strings.TrimSpace(name))} {
		if matchCR(s) {
			return true
		}
	}
	return false
}

func matchCR(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return false
	}
	switch {
	case strings.Contains(s, "code-review"):
		return true
	case strings.HasPrefix(s, "cr-"):
		return true
	case strings.HasSuffix(s, "-cr"):
		return true
	case strings.HasPrefix(s, "wf-cr-"):
		return true
	case strings.HasPrefix(s, "wf-") && strings.HasSuffix(s, "-cr"):
		return true
	default:
		return false
	}
}

// crAtom is a helper the code-review orchestrators call, not a run of its own
// while an orchestrator is imported.
func crAtom(id string) bool {
	id = strings.ToLower(id)
	return strings.HasPrefix(id, "cr-") && !strings.Contains(id, "code-review")
}
