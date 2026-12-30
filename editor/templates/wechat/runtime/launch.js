// Show a frame before loading Wasm. Never acquire a 2D context on the
// display canvas: the game needs this same canvas and WebGL2 context.
module.exports = function launch(options) {
  const info = wx.getWindowInfo();
  const scale = Math.min(info.pixelRatio > 0 ? info.pixelRatio : 1, options.maxDPR > 0 ? options.maxDPR : 2)
    * (options.scale > 0 ? options.scale : 1);
  const canvas = wx.createCanvas();
  const width = Math.max(1, Math.round(info.windowWidth * scale));
  const height = Math.max(1, Math.round(info.windowHeight * scale));
  canvas.width = width;
  canvas.height = height;
  const gl = canvas.getContext("webgl2", {
    alpha: options.alpha, antialias: options.antialias, premultipliedAlpha: true, depth: false
  });
  if (!gl) throw new Error("Onix requires WebGL2");
  globalThis.__onixWeChatSurface = {canvas, gl};

  const bg = options.background;
  const size = Math.min(width, height);
  const side = size * options.logoScale;
  const showAt = Date.now() + options.delay;
  const layers = [];
  let timer, released = false;

  function draw() {
    if (released) return;
    gl.clearColor(...bg, 1);
    gl.clear(gl.COLOR_BUFFER_BIT);
    for (const layer of layers) {
      if (!layer.gpu) continue;
      const {program, texture} = layer.gpu;
      const {width: w, height: h} = layer.image;
      let dw = layer.logo ? side : width, dh = layer.logo ? side : height;
      if (layer.logo || options.fit !== "stretch") {
        const fit = layer.logo || options.fit === "contain" ? Math.min : Math.max;
        const ratio = fit(dw / w, dh / h);
        dw = Math.round(w * ratio);
        dh = Math.round(h * ratio);
      }
      gl.viewport(Math.round((width-dw)/2), Math.round((height-dh)/2), dw, dh);
      gl.enable(gl.BLEND);
      gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
      gl.useProgram(program);
      gl.bindTexture(gl.TEXTURE_2D, texture);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      gl.bindTexture(gl.TEXTURE_2D, null);
      gl.useProgram(null);
      gl.disable(gl.BLEND);
      gl.viewport(0, 0, width, height);
    }
    const elapsed = Date.now() - showAt;
    if (elapsed >= 0 && options.style !== "none") {
      gl.enable(gl.SCISSOR_TEST);
      const x = width / 2;
      const y = options.logo ? Math.max(height*.08, (height-side)/2-size*.075) : height/2;
      const d = Math.max(2, Math.round(size*.006));
      const phase = elapsed * Math.PI / 500;
      const rect = (color, left, bottom, length, alpha) => {
        const a = color[3] * alpha;
        gl.scissor(Math.round(left), Math.round(bottom), Math.round(length), d);
        gl.clearColor(bg[0]+(color[0]-bg[0])*a, bg[1]+(color[1]-bg[1])*a, bg[2]+(color[2]-bg[2])*a, 1);
        gl.clear(gl.COLOR_BUFFER_BIT);
      };
      if (options.style === "bar") {
        const length = size*.32;
        rect(options.track, x-length/2, y, length, 1);
        rect(options.ink, x+length*(.375*Math.sin(phase)-.125), y, length/4, 1);
      } else {
        for (let i = 0; i < 10; i++) {
          const a = phase - i*Math.PI/5;
          rect(options.ink, x+size*.024*Math.cos(a)-d/2, y-size*.024*Math.sin(a)-d/2, d, 1-i*.09);
        }
      }
      gl.disable(gl.SCISSOR_TEST);
    }
    gl.flush();
  }
  draw();
  if (options.style !== "none") {
    timer = setTimeout(function animate() {
      if (released) return;
      draw();
      timer = setTimeout(animate, 33);
    }, options.delay);
  }
  function load(src, logo) {
    if (typeof wx.createImage !== "function") return;
    try {
      const image = wx.createImage();
      const layer = {image, logo};
      layers.push(layer);
      image.onload = () => {
        if (released || !image.width || !image.height) return;
        layer.gpu = uploadImage(gl, image);
        draw();
      };
      image.src = src;
    } catch (error) {
      console.warn("Onix launch image unavailable", error);
    }
  }
  if (options.image) load("launch_background.png", false);
  if (options.logo) load("launch_logo.png", true);
  return {
    draw,
    // Returning to the host after the animation callback lets it composite
    // the cover before the synchronous Go initialization takes the JS thread.
    present() {
      return new Promise(resolve => requestAnimationFrame(() => setTimeout(resolve, 0)));
    },
    release() {
      released = true;
      clearTimeout(timer);
      for (const layer of layers) {
        layer.image.onload = null;
        if (!layer.gpu) continue;
        gl.deleteTexture(layer.gpu.texture);
        gl.deleteProgram(layer.gpu.program);
      }
      layers.length = 0;
    }
  };
};

function uploadImage(gl, image) {
  const program = gl.createProgram();
  const texture = gl.createTexture();
  const attach = (type, source) => {
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(program, shader);
    gl.deleteShader(shader);
  };
  try {
    attach(gl.VERTEX_SHADER, `#version 300 es
      out vec2 uv;
      void main() {
        vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2);
        uv = vec2(p.x, 1.0-p.y);
        gl_Position = vec4(p*2.0-1.0, 0.0, 1.0);
      }`);
    attach(gl.FRAGMENT_SHADER, `#version 300 es
      precision mediump float;
      in vec2 uv;
      uniform sampler2D icon;
      out vec4 color;
      void main() {
        color = texture(icon, uv);
      }`);
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw Error(gl.getProgramInfoLog(program));
    gl.useProgram(program);
    gl.bindTexture(gl.TEXTURE_2D, texture);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, image);
    return {program, texture};
  } catch (error) {
    gl.deleteTexture(texture);
    gl.deleteProgram(program);
    console.warn("Onix launch icon unavailable", error);
    return null;
  } finally {
    gl.bindTexture(gl.TEXTURE_2D, null);
    gl.useProgram(null);
  }
}
