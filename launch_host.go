//go:build (js && !wechat) || android || ios

package onix

// HostLaunchScreen lets the linker omit embedded launch images on platforms
// that keep an independent overlay through the first game presentation.
const HostLaunchScreen = true
