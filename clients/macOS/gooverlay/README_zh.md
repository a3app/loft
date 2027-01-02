# gooverlay

构建 macOS 版本时，使用 `go build -overlay` 替换 Go 标准库 `crypto/x509` 包中针对 Darwin 的文件。

替换文件的版本与模块中指定的 Go 版本一致，参见 `go` 行（`1.26.0`）。Dist 的 `setup-go` 用这个 GOROOT。 `go build -overlay` 不能替换 GOMODCACHE 中的文件，因此请勿将 overlay 指向下载到模块缓存的 Go 工具链。

Go 1.22+ 即使 `CGO_ENABLED=0` 也会通过 `//go:cgo_import_dynamic` 绑定 `SecTrustEvaluateWithError`（macOS 10.14）和 `SecTrustCopyCertificateChain`（12.0）。 10.13 上 dyld 在 `main` 之前退出。

替换后的代码使用 `SecTrustEvaluate` 以及 `SecTrustGetCertificateCount` / `SecTrustGetCertificateAtIndex`（从 10.3 开始提供，当前 SDK 仍支持），并保留 Go 1.26 的 `loadSystemRoots` 在 `root_darwin.go`。Go 1.26 链接器仍写 `LC_BUILD_VERSION` 12.0 （没有 `-macos` 标志）；去掉 12.0 的 Security 符号后，10.13 会加载这个二进制。
