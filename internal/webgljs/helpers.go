// Package webgljs shares WebGL command decoders between the renderer and
// platforms that must ship JavaScript as static source.
package webgljs

const TextureBatch = `
const mipmaps = new Set();
return (commandBytes, pixels, count) => {
 const commands = new Uint32Array(commandBytes.buffer, commandBytes.byteOffset, count*8);
 let bound = null;
 mipmaps.clear();
 gl.activeTexture(0x84c0);
 for (let i=0; i<count; i++) {
  const at=i*8, texture=textures[commands[at]];
  if (bound !== texture) { gl.bindTexture(0x0de1, texture); bound=texture; }
  gl.texSubImage2D(0x0de1, 0, commands[at+1], commands[at+2], commands[at+3], commands[at+4], commands[at+5], 0x1401, pixels, commands[at+6]);
  if (commands[at+7]) mipmaps.add(texture);
 }
 for (const texture of mipmaps) {
  if (bound !== texture) { gl.bindTexture(0x0de1, texture); bound=texture; }
  gl.generateMipmap(0x0de1);
 }
};`

const MeshDraw = `
const bound = new Array(16);
return {
 reset() { bound.fill(null); },
 draw(command) {
  for (let slot=0; slot<16; slot++) {
   const texture=textures[command[slot]];
   if (bound[slot] !== texture) {
    gl.activeTexture(0x84c0+slot); gl.bindTexture(0x0de1, texture); bound[slot]=texture;
   }
  }
  gl.activeTexture(0x84c0);
  const base=command[16]*stride;
  for (let attribute=3; attribute<=14; attribute++) gl.vertexAttribPointer(attribute,4,0x1406,false,stride,base+(attribute-3)*16);
  gl.drawElementsInstanced(0x0004,command[18],command[20] === 2 ? 0x1403 : 0x1405,command[17]*command[20],command[19]);
 }
};`

// WeChat disallows dynamic code generation. Bind the factories before Go starts.
const WeChat = `globalThis.__onixTextureBatch = (gl, textures) => {` + TextureBatch + `
};
globalThis.__onixMeshDraw = (gl, textures, stride) => {` + MeshDraw + `
};`
