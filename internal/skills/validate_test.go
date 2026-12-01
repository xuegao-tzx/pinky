package skills

import "testing"

func TestValidatePipPackageRejectsUnsafe(t *testing.T) {
	bad := []string{"", "-r", "pkg;rm", "https://evil", "foo bar", "$(id)"}
	for _, p := range bad {
		if ValidatePipPackage(p) == nil {
			t.Fatalf("wanted reject %q", p)
		}
	}
	if ValidatePipPackage("requests") != nil {
		t.Fatal("requests should be ok")
	}
}

func TestPyImportNameSafe(t *testing.T) {
	if _, err := PyImportName("requests"); err != nil {
		t.Fatal(err)
	}
	if _, err := PyImportName("bad;import"); err == nil {
		t.Fatal("wanted reject")
	}
}