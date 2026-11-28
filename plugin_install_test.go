package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// makePluginZip writes a zip whose plugin files are under one top-level
// folder, as a GitHub archive has them.
func makePluginZip(t *testing.T, path, topFolder, id string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	add(topFolder+"/plugin.json", `{"id":"`+id+`","name":"`+id+`","version":"1.0.0","kind":"js","main":"index.js"}`)
	add(topFolder+"/index.js", `var exports={};exports.home=function(){return {title:"x"}};globalThis.exports=exports;`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestInstallZipNestedFolder checks a zip with its plugin one folder in is
// installed to plugins/<id> with plugin.json at its root.
func TestInstallZipNestedFolder(t *testing.T) {
	a := testApp(t)
	p := newPlatform(a)
	zipPath := filepath.Join(t.TempDir(), "myplugin.zip")
	makePluginZip(t, zipPath, "myplugin-main", "myplugin")

	if err := p.installZip(zipPath); err != nil {
		t.Fatalf("installZip: %v", err)
	}
	dst := filepath.Join(p.pluginsDir(), "myplugin-main")
	if _, err := os.Stat(filepath.Join(dst, "plugin.json")); err != nil {
		t.Fatalf("plugin.json not at install root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "index.js")); err != nil {
		t.Fatalf("index.js not copied: %v", err)
	}
}
