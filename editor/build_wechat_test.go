package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/onix-engine/onix/resource"
)

func TestWeChatStartupImages(t *testing.T) {
	dir := t.TempDir()
	path := "resources/atlas.webp"
	data, err := os.ReadFile("../images/webp/testdata/vp8l-lossless.webp")
	if err != nil {
		t.Fatal(err)
	}
	var pkg bytes.Buffer
	result, err := resource.Pack(&pkg, []resource.PackInput{
		resource.BytesInput("a", []byte("prefix")), resource.BytesInput(path, data),
		resource.BytesInput("resources/alias.webp", data),
	})
	if err != nil {
		t.Fatal(err)
	}
	remoteDir := t.TempDir()
	var remote bytes.Buffer
	remoteResult, err := resource.Pack(&remote, []resource.PackInput{resource.BytesInput("external", []byte("remote"))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "remote.dat"), remote.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	catalog, err := resource.MarshalCatalog(resource.Catalog{Version: resource.CatalogVersion, Packages: []resource.PackageInfo{{
		Name: "base", File: "base.dat", Required: true, Size: int64(pkg.Len()), Assets: result.Assets, SHA256: sha256.Sum256(pkg.Bytes()),
	}, {
		Name: "remote", File: "remote.dat", URL: "https://example.invalid/remote.dat", Required: true, Dependencies: []string{"base"},
		Size: int64(remote.Len()), Assets: remoteResult.Assets, SHA256: sha256.Sum256(remote.Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"base.dat": pkg.Bytes(), "catalog.bin": catalog, "expected.webp": data} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := weChatImageManifest(dir, remoteDir, []string{"missing.webp"}); err == nil {
		t.Fatal("accepted missing startup image")
	}
	manifest, err := weChatImageManifest(dir, remoteDir, []string{path, "resources/alias.webp"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js needed to execute WeChat image loading")
	}
	if err := copyTemplateDir("templates/wechat/runtime", dir, nil, true); err != nil {
		t.Fatal(err)
	}
	script := `
const fs = require("node:fs"), assert = require("node:assert/strict");
const decode = require("./images");
const manifest = ` + manifest + `;
const expected = fs.readFileSync("expected.webp");
const id = require("node:crypto").createHash("sha256").update(expected).digest("hex").slice(0,32);
assert.equal(manifest.length,1);
assert.equal(manifest[0].id,id);
const bytes = fs.readFileSync("base.dat");
globalThis.__onixPackageData = {"base.dat":new Uint8Array(bytes)};
let src;
globalThis.wx = {createImage:()=>({width:75,height:100,set src(url){src=url;this.onload()}})};
const files = {readFileSync(path, enc, pos, size) {
  assert.equal(path,"resources/base.dat");
  return bytes.subarray(pos,pos+size).toString(enc);
}};
(async()=>{
  const images = await decode(manifest, files);
  assert.equal(images[id].width,75);
  assert.equal(src, "data:image/webp;base64,"+expected.toString("base64"));
  wx.arrayBufferToBase64 = b=>Buffer.from(b).toString("base64");
  assert.ok((await decode(manifest, null))[id]);
  for (const createImage of [
    ()=>({set src(v){this.onerror()}}),
    ()=>({set src(v){this.onload()}}),
    ()=>{throw Error("unsupported")},
    ()=>({})
  ]) {
    wx.createImage = createImage;
    assert.equal(Object.keys(await decode(manifest,files)).length,0);
  }
})().catch(err=>{console.error(err);process.exitCode=1});
`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--disallow-code-generation-from-strings", "-e", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
