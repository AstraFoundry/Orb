module orb.local/desktop

go 1.27.3

require (
	github.com/AstraFoundry/design/packages/mygo v0.2.1-0.20261128180749-65ac772f1528
	github.com/coder/acp-go-sdk v0.20.0
	github.com/egoist/mygo v0.8.3
	github.com/k2-fsa/sherpa-onnx-go-macos/v2 v2.0.3
	github.com/pelletier/go-toml/v2 v2.4.3
	modernc.org/sqlite v1.64.0
	orb.local/core v0.0.0
)

require (
	github.com/coder/websocket v1.8.14
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	orb.local/orbd v0.0.0
)

replace orb.local/core => ../../packages/core

tool github.com/egoist/mygo/cmd/mygo

replace orb.local/orbd => ../orbd
