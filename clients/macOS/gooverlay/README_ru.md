# gooverlay

При сборке для macOS команда `go build -overlay` заменяет файлы пакета `crypto/x509` стандартной библиотеки Go, предназначенные для Darwin.

Версия совпадает со строкой `go` в модуле (`1.26.0`). Сборка dist через `setup-go` использует этот GOROOT. `go build -overlay` не может заменять файлы в GOMODCACHE, поэтому в параметре overlay нельзя указывать путь к инструментам Go, загруженным в кэш модулей.

Go 1.22+ привязывает `SecTrustEvaluateWithError` (macOS 10.14) и `SecTrustCopyCertificateChain` (12.0) через `//go:cgo_import_dynamic` даже при `CGO_ENABLED=0`. Из-за этого на 10.13 загрузчик dyld завершает работу ещё до `main`.

Эта копия использует `SecTrustEvaluate` и `SecTrustGetCertificateCount` / `SecTrustGetCertificateAtIndex` (доступны с 10.3 и всё ещё есть в текущих SDK) и сохраняет `loadSystemRoots` из Go 1.26 в `root_darwin.go`. Компоновщик Go 1.26 по-прежнему записывает `LC_BUILD_VERSION` 12.0 (флага `-macos` нет), но 10.13 загружает такой исполняемый файл, если в нём не осталось символов Security из 12.0.
