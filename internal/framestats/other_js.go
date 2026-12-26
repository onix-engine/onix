//go:build !wechat

package framestats

func StartUpload() int { return 0 }
func EndUpload(int)    {}
