package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// declaredRequirements reads only YAML front matter, not heuristics or model JSON.
func declaredRequirements(body string) SkillRequirements {
	req := SkillRequirements{
		Bins:    splitCSV(frontValue(body, "requires_bins")),
		Env:     splitCSV(frontValue(body, "requires_env")),
		Pip:     splitCSV(frontValue(body, "requires_pip")),
		Files:   splitCSV(frontValue(body, "requires_files")),
		NeedsPy: strings.EqualFold(frontValue(body, "requires_python"), "true") || frontValue(body, "requires_python") == "1",
	}
	req.Bins = append(req.Bins, splitCSV(frontValue(body, "requires-bins"))...)
	req.Env = append(req.Env, splitCSV(frontValue(body, "requires-env"))...)
	req.Pip = append(req.Pip, splitCSV(frontValue(body, "requires-pip"))...)
	return sanitizeRequirements(req)
}

// AutofixReadiness installs missing declared Python deps into Pinky's venv.
// Model-inferred pip packages are not installed automatically.
func AutofixReadiness(ctx context.Context, skillID string, sk Skill, body string) (notes []string) {
	if pythonDataDir == "" || sk.Dir == "" {
		return nil
	}
	decl := declaredRequirements(body)
	heur := heuristicRequirements(body, decl)
	needsPy := decl.NeedsPy || heur.NeedsPy
	if len(decl.Pip) == 0 && !needsPy {
		return nil
	}
	if err := EnsureAppVenv(ctx); err != nil {
		notes = append(notes, "app python venv: "+err.Error())
		return notes
	}
	declPip := map[string]bool{}
	for _, p := range decl.Pip {
		declPip[p] = true
	}
	reqPath := filepath.Join(sk.Dir, "requirements.txt")
	hasReqFile := false
	if st, err := os.Stat(reqPath); err == nil && !st.IsDir() {
		hasReqFile = true
	}
	if declPip["requirements.txt"] || (hasReqFile && needsPy) {
		if hasReqFile && !pipRequirementsFileInstalled(skillID, reqPath) {
			if err := RunPipInstallRequirements(ctx, skillID, sk.Dir); err != nil {
				notes = append(notes, err.Error())
			} else {
				notes = append(notes, "installed requirements.txt into app python venv")
				diagLog().Info("skill autofix pip", "skill", skillID, "target", "requirements.txt")
			}
		}
	}
	for _, pkg := range heur.Pip {
		if pkg == "requirements.txt" || declPip[pkg] {
			continue
		}
		if ValidatePipPackage(pkg) != nil {
			continue
		}
		py := findPython()
		if py != "" && pipHas(py, pkg) {
			continue
		}
		if err := RunPipInstall(ctx, pkg); err != nil {
			notes = append(notes, err.Error())
			continue
		}
		notes = append(notes, "installed "+pkg+" into app python venv (heuristic)")
		diagLog().Info("skill autofix pip", "skill", skillID, "pkg", pkg, "source", "heuristic")
	}
	py := findPython()
	for _, pkg := range decl.Pip {
		if pkg == "requirements.txt" || !declPip[pkg] {
			continue
		}
		if ValidatePipPackage(pkg) != nil {
			continue
		}
		if py != "" && pipHas(py, pkg) {
			continue
		}
		if err := RunPipInstall(ctx, pkg); err != nil {
			notes = append(notes, err.Error())
			continue
		}
		notes = append(notes, "installed "+pkg+" into app python venv")
		diagLog().Info("skill autofix pip", "skill", skillID, "pkg", pkg)
	}
	return notes
}