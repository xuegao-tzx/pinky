package skills

// ProbeRequirements returns what readiness checks should enforce.
// Model-inferred environment variables are advisory only: blocking
// waits on declared front matter and conservative heuristics in the
// skill text so a hallucinated ENV name does not mark a skill blocked.
// Bins, pip, files, and python still use the merged requirement set.
func ProbeRequirements(body string, req SkillRequirements) SkillRequirements {
	if !req.Inferred {
		return req
	}
	decl := declaredRequirements(body)
	heur := heuristicRequirements(body, decl)
	out := req
	out.Env = uniq(append(decl.Env, heur.Env...))
	return sanitizeRequirements(out)
}