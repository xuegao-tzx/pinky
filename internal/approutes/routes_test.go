package approutes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddAppThenProtocol(t *testing.T) {
	c, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Add(App{Name: "HelloBike", AndroidPackage: "com.jingyao.easybike", IOSBundleID: "com.jingyao.easybike"}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddProtocol("HelloBike", Route{Name: "ride", Path: "hellobike://hellobike.com/ride"}); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateProtocol("HelloBike", "ride", Route{Name: "ride", Path: "hellobike://hellobike.com/ride?bike={bikeId}"}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Resolve("HelloBike", "ride", "", map[string]string{"bikeId": "7"})
	if err != nil || got.URI != "hellobike://hellobike.com/ride?bike=7" || got.AndroidPackage != "com.jingyao.easybike" {
		t.Fatalf("%+v %v", got, err)
	}
	prompt := c.Prompt()
	if !strings.Contains(prompt, "<apps>") || !strings.Contains(prompt, "package: com.jingyao.easybike") || !strings.Contains(prompt, "ride: hellobike://hellobike.com/ride?bike={bikeId}") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	apps := c.List()
	if apps[0].AndroidPackage != "com.jingyao.easybike" || len(apps[0].Routes) != 1 {
		t.Fatalf("%+v", apps)
	}
}

func TestResolveHelloBike(t *testing.T) {
	c, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	err = c.Add(App{
		Name:           "HelloBike",
		Scheme:         "hellobike://hellobike.com/",
		AndroidPackage: "com.jingyao.easybike",
		IOSBundleID:    "com.jingyao.easybike",
		Routes: []Route{
			{Name: "home", Path: "{scheme}"},
			{Name: "ride", Path: "{scheme}ride?bike={bikeId}"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Resolve("HelloBike", "ride", "", map[string]string{"bikeId": "42"})
	if err != nil {
		t.Fatal(err)
	}
	if got.URI != "hellobike://hellobike.com/ride?bike=42" || got.AndroidPackage != "com.jingyao.easybike" || got.IOSBundleID != "com.jingyao.easybike" {
		t.Fatalf("%+v", got)
	}
	byPkg, err := c.Resolve("com.jingyao.easybike", "home", "", nil)
	if err != nil || byPkg.URI != "hellobike://hellobike.com/" {
		t.Fatalf("%+v %v", byPkg, err)
	}
	raw, err := c.Resolve("HelloBike", "", "hellobike://hellobike.com/scan", nil)
	if err != nil || raw.URI != "hellobike://hellobike.com/scan" || raw.AndroidPackage == "" {
		t.Fatalf("%+v %v", raw, err)
	}
	path := filepath.Join(t.TempDir(), "app-routes.yaml")
	c.path = path
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.List()) != 1 || again.List()[0].AndroidPackage != "com.jingyao.easybike" {
		t.Fatalf("%+v", again.List())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := again.AddProtocol("HelloBike", Route{Name: "scan", Path: "{scheme}scan"}); err != nil {
		t.Fatal(err)
	}
	if err := again.UpdateProtocol("HelloBike", "scan", Route{Name: "scan", Path: "{scheme}scan?from=home"}); err != nil {
		t.Fatal(err)
	}
	if err := again.DeleteProtocol("HelloBike", "home"); err != nil {
		t.Fatal(err)
	}
	got, err = again.Resolve("HelloBike", "scan", "", nil)
	if err != nil || got.URI != "hellobike://hellobike.com/scan?from=home" || got.AndroidPackage != "com.jingyao.easybike" {
		t.Fatalf("protocol: %+v %v", got, err)
	}
	prompt := again.Prompt()
	for _, want := range []string{"id: HelloBike", "package: com.jingyao.easybike", "scan: {scheme}scan?from=home", "<apps>"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q\n%s", want, prompt)
		}
	}
}
