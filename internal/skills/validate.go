package skills

import (
	"errors"
	"regexp"
	"strings"
)

var (
	pipPackageRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?(\[[^\]]+\])?$`)
	pyImportRE   = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)*$`)
	binNameRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
)

// ValidatePipPackage rejects strings unsafe for pip install --user.
func ValidatePipPackage(pkg string) error {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return errors.New("skills: empty package name")
	}
	if strings.HasPrefix(pkg, "-") {
		return errors.New("skills: invalid package name")
	}
	if strings.ContainsAny(pkg, " \t\n\r;/\\$`|&;<>") {
		return errors.New("skills: invalid package name")
	}
	if strings.Contains(pkg, "://") {
		return errors.New("skills: invalid package name")
	}
	if !pipPackageRE.MatchString(pkg) {
		return errors.New("skills: invalid package name")
	}
	return nil
}

// PyImportName maps a pip package to a safe import name for python -c.
func PyImportName(pkg string) (string, error) {
	if err := ValidatePipPackage(pkg); err != nil {
		return "", err
	}
	name := pkg
	if i := strings.Index(name, "["); i >= 0 {
		name = name[:i]
	}
	name = strings.ReplaceAll(name, "-", "_")
	if !pyImportRE.MatchString(name) {
		return "", errors.New("skills: invalid import name")
	}
	return name, nil
}

// ValidateBinName checks a single PATH binary name.
func ValidateBinName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || !binNameRE.MatchString(name) {
		return errors.New("skills: invalid binary name")
	}
	return nil
}