const bootTime = Date.now();
const Go = require('./runtime/wasm_exec');

__WEBGL_HELPERS__

const go = new Go();
const fileSystem = wx.getFileSystemManager();
const textEncoder = require('./runtime/text_encoder');
const decodeCatalog = (data) => {
  let offset = 0;
  const take = (length) => {
    if (offset + length > data.length) throw new Error("truncated resource catalog");
    const value = data.subarray(offset, offset + length);
    offset += length;
    return value;
  };
  const uvarint = () => {
    let value = 0;
    let factor = 1;
    for (let index = 0; index < 10; index++) {
      const byte = take(1)[0];
      value += (byte & 0x7f) * factor;
      if ((byte & 0x80) === 0) {
        if (!Number.isSafeInteger(value)) throw new Error("resource catalog integer overflow");
        return value;
      }
      factor *= 128;
    }
    throw new Error("invalid resource catalog varint");
  };
  const decoder = new textEncoder.TextDecoder();
  const string = () => decoder.decode(take(uvarint()));
  const strings = () => Array.from({length: uvarint()}, string);
  const magic = [79, 78, 73, 88, 67, 65, 84, 50];
  if (!magic.every((value) => take(1)[0] === value)) throw new Error("invalid resource catalog marker");
  if (uvarint() !== 2) throw new Error("unsupported resource catalog version");
  const packages = Array.from({length: uvarint()}, () => {
    const name = string();
    const file = string();
    take(32);
    uvarint();
    const requiredByte = take(1)[0];
    if (requiredByte > 1) throw new Error("invalid resource catalog required flag");
    const required = requiredByte === 1;
    const dependencies = strings();
    const assets = uvarint();
    for (let index = 0; index < assets; index++) {
      string();
      uvarint();
      take(4);
      take(16);
    }
    return {name, file, required, dependencies};
  });
  if (offset !== data.length) throw new Error("resource catalog has trailing data");
  return packages;
};
const loadResources = () => {
  const catalogData = new Uint8Array(fileSystem.readFileSync("resources/catalog.bin"));
  const catalog = decodeCatalog(catalogData);
  const packages = new Map(catalog.map((item) => [item.name, item]));
  const required = new Set();
  const add = (name) => {
    if (required.has(name)) return;
    const item = packages.get(name);
    if (!item) throw new Error(`resource package not found: ${name}`);
    item.dependencies.forEach(add);
    required.add(name);
  };
  catalog.filter((item) => item.required).forEach((item) => add(item.name));
  globalThis.__onixCatalogData = catalogData;
  globalThis.__onixPackageData = {};
  required.forEach((name) => {
    const item = packages.get(name);
    globalThis.__onixPackageData[item.file] = new Uint8Array(fileSystem.readFileSync(`resources/${item.file}`));
  });
};

let stage = "launch";
let memory;
let lastMark = bootTime;
globalThis.__onixStartup = (name) => {
  const now = Date.now();
  console.log("[Onix]", name, now - lastMark, "ms", "total", now - bootTime, "ms");
  lastMark = now;
  if (name === "first frame") {
    if (globalThis.__onixStartupImages) {
      const unused = Object.keys(globalThis.__onixStartupImages).length;
      if (unused) console.log("[Onix] unused startup images", unused);
    }
    delete globalThis.__onixStartup;
    delete globalThis.__onixStartupImages;
    stage = "event loop";
  }
};
function report(event) {
  console.log("[Onix]", event, stage, Date.now() - bootTime, "ms",
    "wasm MiB", memory ? memory.buffer.byteLength / 1048576 : 0);
}
if (typeof wx.onMemoryWarning === "function") {
  wx.onMemoryWarning(() => report("memory warning"));
}

async function start() {
  const cover = require("./runtime/launch")(__WECHAT_WINDOW__);
  const mode = typeof GameGlobal === "undefined" ? {} : GameGlobal;
  console.log("[Onix] boot", "iOS high performance", !!mode.isIOSHighPerformanceMode,
    "plus", !!mode.isIOSHighPerformanceModePlus);
  let instance;
  try {
    await cover.present();
    stage = "resources";
    const [result, images] = await Promise.all([
      WXWebAssembly.instantiate("resources/__WASM_FILENAME__", go.importObject).then(result => {
        console.log("[Onix] Wasm ready", Date.now() - bootTime, "ms");
        return result;
      }),
      Promise.resolve().then(() => {
        loadResources();
        stage = "instantiate and decode";
        cover.draw(0.45);
        return require("./runtime/images")(__WECHAT_IMAGES__, fileSystem);
      })
    ]);
    globalThis.__onixStartupImages = images;
    instance = result.instance;
    memory = instance.exports.mem;
    stage = "preallocation";
    report("instantiated");
    // Grow once before Go creates its typed views. Repeated small growth
    // during asset decoding can leave old backing stores pending collection.
    const pages = __WECHAT_INITIAL_MIB__ * 16 - memory.buffer.byteLength / 65536;
    if (pages > 0 && typeof memory.grow === "function") {
      try {
        memory.grow(pages);
      } catch (err) {
        console.warn("[Onix] Wasm preallocation unavailable", err);
      }
    }
    cover.draw(0.8);
    await cover.present();
  } finally {
    cover.release();
  }
  // GOMEMLIMIT is a soft Go GC target. Wasm and GPU memory can exceed it.
  const limit = __WECHAT_GC_MIB__;
  if (limit > 0) go.env.GOMEMLIMIT = limit + "MiB";
  stage = "Go startup";
  report("start");
  lastMark = Date.now();
  const running = go.run(instance);
  stage = go.exited ? "exited" : "waiting for first frame";
  report("Go returned control");
  return running;
}

start().catch(err => console.error("Failed to start Onix", err));
