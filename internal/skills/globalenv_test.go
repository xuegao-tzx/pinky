package skills

import (
	"path/filepath"
	"testing"
)

func TestGlobalEnvStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skill-global-env.json")
	st, err := OpenGlobalEnvStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set("ACCESS_KEY", "place-holder"); err != nil {
		t.Fatal(err)
	}
	st2, _ := OpenGlobalEnvStore(path)
	if st2.Get("ACCESS_KEY") != "place-holder" {
		t.Fatal("reload")
	}
	names := st2.Names()
	if len(names) != 1 || names[0] != "ACCESS_KEY" {
		t.Fatalf("%v", names)
	}
}