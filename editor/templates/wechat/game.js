const bootTime = Date.now();
const Go = require('./runtime/wasm_exec');

__WEBGL_HELPERS__

const go = new Go();
const fileSystem = wx.getFileSystemManager();
const textEncoder = require('./runtime/text_encoder');
const decodeCatalog = (data) => {
  let offset = 0;
  const skip = (length) => {
    offset += length;
    if (offset > data.length) throw new Error("truncated resource catalog");
  };
  const uvarint = () => {
    let value = 0;
    let factor = 1;
    for (let index = 0; index < 10; index++) {
      const byte = data[offset++];
      if (byte === undefined) throw new Error("truncated resource catalog");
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
  const string = () => {
    const length = uvarint();
    skip(length);
    return decoder.decode(data.subarray(offset - length, offset));
  };
  const strings = () => Array.from({length: uvarint()}, string);
  const magic = [79, 78, 73, 88, 67, 65, 84, 51];
  if (data.length < magic.length) throw new Error("truncated resource catalog");
  if (!magic.every((value) => data[offset++] === value)) throw new Error("invalid resource catalog marker");
  if (uvarint() !== 3) throw new Error("unsupported resource catalog version");
  const packages = Array.from({length: uvarint()}, () => {
    const name = string();
    const file = string();
    const url = string();
    skip(32);
    uvarint();
    const requiredByte = data[offset++];
    if (requiredByte === undefined) throw new Error("truncated resource catalog");
    if (requiredByte > 1) throw new Error("invalid resource catalog required flag");
    const required = requiredByte === 1;
    const dependencies = strings();
    const assets = uvarint();
    for (let index = 0; index < assets; index++) {
      skip(uvarint()); // Path
      uvarint(); // Size
      skip(20); // CRC32 and ContentID
    }
    return {name, file, url, required, dependencies};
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
    required.add(name);
    item.dependencies.forEach(add);
  };
  catalog.filter((item) => item.required).forEach((item) => add(item.name));
  globalThis.__onixCatalogData = catalogData;
  globalThis.__onixPackageData = {};
  required.forEach((name) => {
    const item = packages.get(name);
    if (item.url) return;
    globalThis.__onixPackageData[item.file] = new Uint8Array(fileSystem.readFileSync(`resources/${item.file}`));
  });
};

globalThis.__onixReadPackage = (file, url, size, done) => {
  let task;
  const finish = value => {
    const callback = done;
    done = null;
    if (callback) callback(value);
  };
  const bytes = data => finish(data && data.byteLength === size
    ? new Uint8Array(data) : `invalid package size: ${file}`);
  try {
    if (!url) {
      bytes(fileSystem.readFileSync(`resources/${file}`));
    } else {
      task = wx.request({
        url, responseType: "arraybuffer",
        success: res => res.statusCode === 200 ? bytes(res.data) : finish(`load ${file}: ${res.statusCode}`),
        fail: err => finish(err.errMsg || `load ${file} failed`),
      });
    }
  } catch (err) {
    finish(String(err));
  }
  return () => { done = null; if (task) task.abort(); };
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
  const cover = __WECHAT_LAUNCH__;
  const mode = typeof GameGlobal === "undefined" ? {} : GameGlobal;
  console.log("[Onix] boot", "iOS high performance", !!mode.isIOSHighPerformanceMode,
    "plus", !!mode.isIOSHighPerformanceModePlus);
  let instance;
  try {
    if (cover) await cover.present();
    stage = "resources";
    const [result, images] = await Promise.all([
      WXWebAssembly.instantiate("resources/__WASM_FILENAME__", go.importObject).then(result => {
        console.log("[Onix] Wasm ready", Date.now() - bootTime, "ms");
        return result;
      }),
      Promise.resolve().then(() => {
        loadResources();
        stage = "instantiate and decode";
        if (cover) cover.draw();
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
    if (cover) cover.draw();
    if (cover) await cover.present();
  } finally {
    if (cover) cover.release();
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
