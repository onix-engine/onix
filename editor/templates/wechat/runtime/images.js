// Decode just the requested startup textures while WXWebAssembly compiles.
// Keep the packaged bytes available for normal Go decoding on any failure.
module.exports = async function decodeImages(manifest, fs) {
  if (!manifest.length || typeof wx.createImage !== "function") return null;
  const start = Date.now();
  const images = Object.create(null);
  const pending = new Set();
  function imageData(item) {
    const bytes = globalThis.__onixPackageData[item.file];
    if (!bytes || item.offset < 0 || item.size <= 0 || item.offset + item.size > bytes.length) return null;
    const expected = Math.ceil(item.size/3)*4;
    if (typeof wx.arrayBufferToBase64 === "function") {
      try {
        const data = wx.arrayBufferToBase64(bytes.slice(item.offset, item.offset + item.size).buffer);
        if (typeof data === "string" && data.length === expected) return data;
      } catch (error) {
        // Some hosts only support the file system's binary encodings.
      }
    }
    const data = fs.readFileSync("resources/" + item.file, "base64", item.offset, item.size);
    return typeof data === "string" && data.length === expected ? data : null;
  }
  function load(item) {
    return new Promise(resolve => {
      let image;
      function finish(ok) {
        if (!pending.delete(finish)) return;
        if (image) {
          image.onload = image.onerror = null;
          if (ok && image.width === item.width && image.height === item.height) images[item.id] = image;
        }
        resolve();
      }
      pending.add(finish);
      try {
        const data = imageData(item);
        if (!data) return finish(false);
        image = wx.createImage();
        image.onload = () => finish(true);
        image.onerror = () => finish(false);
        image.src = "data:image/webp;base64," + data;
      } catch (error) {
        finish(false);
      }
    });
  }
  // Some hosts never deliver an error for an unsupported image source.
  const timer = setTimeout(() => pending.forEach(finish => finish(false)), 1200);
  try {
    await Promise.all(manifest.map(load));
  } finally {
    clearTimeout(timer);
  }
  console.log("[Onix] native WebP", Object.keys(images).length + "/" + manifest.length, Date.now()-start, "ms");
  return images;
};
