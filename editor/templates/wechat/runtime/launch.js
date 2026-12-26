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
  const light = bg[0]*0.21 + bg[1]*0.72 + bg[2]*0.07 > 0.55;
  const ink = bg.map(c => 0.36*c + (light ? 0 : 0.64));
  const track = bg.map((c, i) => 0.76*c + 0.24*ink[i]);
  const side = Math.max(1, Math.round(Math.min(width, height)*0.24));
  const x = Math.round((width-side)/2);
  const y = Math.round((height-side)/2);
  const thickness = Math.max(1, Math.round(3*scale));
  let image, logo, progress = 0;

  function draw(fraction) {
    progress = fraction;
    gl.clearColor(...bg, 1);
    gl.clear(gl.COLOR_BUFFER_BIT);
    if (logo) {
      gl.viewport(x, y, side, side);
      gl.useProgram(logo.program);
      gl.bindTexture(gl.TEXTURE_2D, logo.texture);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      gl.bindTexture(gl.TEXTURE_2D, null);
      gl.useProgram(null);
      gl.viewport(0, 0, width, height);
    }
    gl.enable(gl.SCISSOR_TEST);
    const bar = (color, length) => {
      gl.scissor(x, Math.round(y-side*0.22), length, thickness);
      gl.clearColor(...color, 1);
      gl.clear(gl.COLOR_BUFFER_BIT);
    };
    bar(track, side);
    bar(ink, Math.max(1, Math.round(side*fraction)));
    gl.disable(gl.SCISSOR_TEST);
    gl.flush();
  }
  draw(0.12);

  // The bundled icon is optional. Never wait on an image callback or allow
  // a late callback to draw over the running game.
  if (typeof wx.createImage === "function") {
    try {
      image = wx.createImage();
      image.onload = () => {
        if (!image) return;
        logo = uploadIcon(gl, image, bg);
        draw(progress);
      };
      image.src = "icon.png";
    } catch (error) {
      console.warn("Onix launch icon unavailable", error);
    }
  }
  return {
    draw,
    // Returning to the host after the animation callback lets it composite
    // the cover before the synchronous Go initialization takes the JS thread.
    present() {
      return new Promise(resolve => requestAnimationFrame(() => setTimeout(resolve, 0)));
    },
    release() {
      if (image) image.onload = null;
      image = null;
      if (logo) {
        gl.deleteTexture(logo.texture);
        gl.deleteProgram(logo.program);
        logo = null;
      }
    }
  };
};

function uploadIcon(gl, image, background) {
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
      uniform vec3 background;
      out vec4 color;
      void main() {
        vec4 src = texture(icon, uv);
        float d = length(max(abs(uv-0.5)-0.31, 0.0));
        float mask = 1.0-smoothstep(0.18, 0.19, d);
        color = vec4(mix(background, src.rgb, src.a*mask), 1.0);
      }`);
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw Error(gl.getProgramInfoLog(program));
    gl.useProgram(program);
    gl.uniform3f(gl.getUniformLocation(program, "background"), ...background);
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
