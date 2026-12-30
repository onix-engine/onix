package editor

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/resource"
)

func TestTemplateCatalogDecoders(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute template catalog decoders")
	}
	data, err := resource.MarshalCatalog(resource.Catalog{
		Version: resource.CatalogVersion,
		Packages: []resource.PackageInfo{
			{
				Name: "base", File: "base.dat", SHA256: [32]byte{1}, Size: 256, Required: true,
				Assets: []resource.AssetInfo{
					{Path: "resources/project.json", Size: 300, Checksum: 0x12345678, ContentID: resource.ContentID{1}},
					{Path: "resources/海岸.svg", Size: 16384, ContentID: resource.ContentID{2}},
				},
			},
			{
				Name: "chapter", File: "chapter.dat", URL: "https://example.com/chapter.dat", SHA256: [32]byte{2}, Size: 65536,
				Dependencies: []string{"base"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path string
		end  string
	}{
		{"templates/web/index.html", "const start ="},
		{"templates/wechat/game.js", "let stage ="},
	} {
		t.Run(test.path, func(t *testing.T) {
			source, err := buildTemplates.ReadFile(test.path)
			if err != nil {
				t.Fatal(err)
			}
			_, decoder, ok := strings.Cut(string(source), "const decodeCatalog =")
			if !ok {
				t.Fatal("catalog decoder is missing")
			}
			decoder, _, ok = strings.Cut(decoder, test.end)
			if !ok {
				t.Fatal("catalog decoder boundary is missing")
			}
			script := "const textEncoder = {TextDecoder};\nconst decodeCatalog =" + decoder + `
const assert = require("node:assert/strict");
const data = new Uint8Array(require("node:fs").readFileSync(0));
assert.deepEqual(decodeCatalog(data), [
  {name: "base", file: "base.dat", url: "", required: true, dependencies: []},
  {name: "chapter", file: "chapter.dat", url: "https://example.com/chapter.dat", required: false, dependencies: ["base"]},
]);
for (let length = 0; length < data.length; length++) {
  assert.throws(() => decodeCatalog(data.subarray(0, length)), /truncated resource catalog/);
}
const corrupt = data.slice();
corrupt[0] = 0;
assert.throws(() => decodeCatalog(corrupt), /invalid resource catalog marker/);
corrupt.set(new TextEncoder().encode("ONIXCAT1"));
assert.throws(() => decodeCatalog(corrupt), /invalid resource catalog marker/);
corrupt.set(data);
corrupt[8] = 1;
assert.throws(() => decodeCatalog(corrupt), /unsupported resource catalog version/);
assert.throws(() => decodeCatalog(new Uint8Array([...data, 0])), /trailing data/);
const calls = [];
function read(path) {
  calls.push(path);
  if (path === "resources/catalog.bin") return data.buffer;
  if (path === "resources/base.dat") return new Uint8Array([1]).buffer;
  if (path === "resources/local.dat") return new Uint8Array([2]).buffer;
  if (path === "https://example.com/chapter.dat") return new Uint8Array([3]).buffer;
  throw new Error("unexpected path: " + path);
}
const fileSystem = {readFileSync: read};
const wx = {request({url, responseType, success}) {
  assert.equal(responseType, "arraybuffer");
  success({statusCode:200, data:read(url)});
}};
const fetch = async url => ({ok:true, arrayBuffer:async () => read(url)});
async function testPackages() {
  await loadResources();
  assert.deepEqual(calls, ["resources/catalog.bin", "resources/base.dat"]);
  if (globalThis.crypto?.subtle && typeof __onixPackageDigests !== "undefined") {
    const input = __onixPackageData["base.dat"];
    assert.deepEqual(await __onixPackageDigests.get(input), await crypto.subtle.digest("SHA-256", input));
  }
  const load = (name, url) => new Promise(resolve => __onixReadPackage(name, url, 1, resolve));
  assert.deepEqual(await load("local.dat", ""), new Uint8Array([2]));
  assert.deepEqual(await load("chapter.dat", "https://example.com/chapter.dat"), new Uint8Array([3]));
}
testPackages().catch(err => { console.error(err); process.exitCode = 1; });
`
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, node, "-e", script)
			command.Stdin = bytes.NewReader(data)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("catalog decoder failed: %v\n%s", err, output)
			}
		})
	}
}

func TestWeChatReleaseEntry(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute the WeChat entry point")
	}
	dir := t.TempDir()
	options := DefaultBuildOptions(dir)
	options.Platform, options.Mode = BuildPlatformWeChat, BuildModeRelease
	catalog, err := resource.MarshalCatalog(resource.Catalog{
		Version: resource.CatalogVersion,
		Packages: []resource.PackageInfo{
			{Name: "base", File: "base.dat", Required: true, Size: 256, SHA256: [32]byte{1}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const script = `
const assert = require("node:assert/strict");
const catalog = new Uint8Array(require("node:fs").readFileSync(0));
const gl = {
  clearColor() {}, clear() {}, enable() {}, disable() {}, scissor() {},
  flush() { paints++; }
};
const canvas = {
  getContext(type, attrs) {
    assert.equal(type, "webgl2");
    assert.deepEqual(attrs, {alpha:false, antialias:false, premultipliedAlpha:true, depth:false});
    return gl;
  }
};
const enabled = process.argv[1] !== "disabled";
let paints = 0, presented = 0, compiling = false, warning;
globalThis.requestAnimationFrame = cb => {
  assert.ok(enabled, "disabled launch waited for a frame");
  setImmediate(() => { presented = paints; cb(); });
};
globalThis.wx = {
  getWindowInfo: () => ({windowWidth: 375, windowHeight: 800, pixelRatio: 3}),
  createCanvas: () => canvas,
  onMemoryWarning(cb) { warning = cb; },
  getFileSystemManager: () => ({
    readFileSync(path) {
      assert.ok((!enabled || presented) && compiling, "read resources before presenting or starting compilation");
      if (path === "resources/catalog.bin") return catalog.buffer;
      assert.equal(path, "resources/base.dat");
      return new Uint8Array(256).fill(42).buffer;
    }
  })
};
let started = false;
globalThis.WXWebAssembly = {
  async instantiate(path, imports) {
    assert.ok(!enabled || presented, "compiled before presenting");
    compiling = true;
    assert.equal(path, "resources/main.wasm.br");
    assert.equal(typeof imports.gojs["runtime.wasmExit"], "function");
    const limited = process.argv[1] === "limited";
    const mem = new WebAssembly.Memory({initial: 1, maximum: limited ? 1 : 1536});
    return {instance: {exports: {
      mem,
      run() {
        if (enabled) {
          assert.ok(presented >= 2);
          assert.equal(globalThis.__onixWeChatSurface.canvas, canvas);
          assert.equal(globalThis.__onixWeChatSurface.gl, gl);
          assert.deepEqual([canvas.width,canvas.height], [750,1600]);
        } else {
          assert.equal(globalThis.__onixWeChatSurface, undefined);
        }
        assert.equal(mem.buffer.byteLength, limited ? 65536 : 96 * 1048576);
        assert.ok(Buffer.from(mem.buffer,4096,512).includes("GOMEMLIMIT=72MiB"));
        warning();
        // Go's monotonic clock must work even with no wx performance API.
        const view = new DataView(mem.buffer);
        const tick = () => {
          imports.gojs["runtime.nanotime1"](0);
          return view.getBigInt64(8, true);
        };
        const now = Date.now;
        const first = tick();
        Date.now = () => now() - 10000;
        assert.equal(tick(), first);
        Date.now = now;
        assert.deepEqual(globalThis.__onixCatalogData, catalog);
        assert.deepEqual(globalThis.__onixPackageData["base.dat"], new Uint8Array(256).fill(42));
        const batch = globalThis.__onixTextureBatch({}, []);
        const mesh = globalThis.__onixMeshDraw({}, [], 192);
        assert.equal(typeof batch, "function");
        assert.equal(typeof mesh.draw, "function");
        assert.equal(typeof mesh.reset, "function");
        started = true;
      }
    }}};
  }
};
require("./game.js");
process.on("beforeExit", () => assert.ok(started, "WeChat entry did not start Go"));
`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, mode := range []string{"default", "limited", "disabled"} {
		dir := t.TempDir()
		spec := project.ProjectSpec{Launch: &project.LaunchConfig{Enabled: new(mode != "disabled")}}
		if err := copyWeChatTemplates(dir, wasmTemplateVars(options, false), &spec); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "runtime", "launch.js")); mode == "disabled" && !os.IsNotExist(err) {
			t.Fatal("disabled launch still ships runtime/launch.js")
		}
		cmd := exec.CommandContext(ctx, node, "--disallow-code-generation-from-strings", "-e", script, mode)
		cmd.Dir = dir
		cmd.Stdin = bytes.NewReader(catalog)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("WeChat entry %s failed: %v\n%s", mode, err, output)
		}
	}
}
