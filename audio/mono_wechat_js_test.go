//go:build wechat

package audio

import (
	"syscall/js"
	"testing"
)

func TestWechatMonoUpload(t *testing.T) {
	g := js.Global()
	defer g.Set("wx", g.Get("wx"))
	old, oldErr := webDevice.ctx, webDevice.err
	defer func() { webDevice.ctx, webDevice.err = old, oldErr }()
	webDevice.ctx, webDevice.err = js.Undefined(), nil
	wx := g.Call("eval", `({
		createWebAudioContext() { return this },
		resume(){},
		createGain(){ return {gain:{},connect(){},disconnect(){}} },
		createBuffer(channels, frames, rate) {
			if (channels !== 1) throw Error("unexpected stereo expansion");
			this.data = new Float32Array(frames);
			this.calls = 0;
			return {copyToChannel: (samples, channel, offset) => {
				if (channel !== 0 || samples.length>32768) throw Error("invalid chunk");
				this.data.set(samples, offset);
				this.calls++;
			}}
		}
	})`)
	g.Set("wx", wx)
	if _, err := PrepareMonoPlayer(nil)(); err == nil {
		t.Fatal("accepted empty track")
	}
	data := make([]float32, 65539)
	for i := range data {
		data[i] = float32(i) / 65536
	}
	next := PrepareMonoPlayer(data)
	for i := 1; i <= 3; i++ {
		player, err := next()
		if err != nil || wx.Get("calls").Int() != i || (player != nil) != (i == 3) {
			t.Fatalf("step %d: %v, %v", i, player, err)
		}
		if player != nil {
			if player.Duration() != framesDuration(len(data)) {
				t.Fatal("wrong duration")
			}
			if err := player.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, i := range []int{0, 32767, 32768, 65535, 65536, 65538} {
		if got := float32(wx.Get("data").Index(i).Float()); got != data[i] {
			t.Fatalf("sample %d: got %v, want %v", i, got, data[i])
		}
	}
}
