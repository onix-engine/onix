//go:build !wechat

package onix

const wechatFrameLoop = false

func beginFrameStats() int   { return 0 }
func endFrameStats(int, int) {}
