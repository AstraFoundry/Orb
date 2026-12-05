module orb.local/desktop

go 1.27.3

require (
	github.com/AstraFoundry/design/packages/mygo v0.2.1-0.20261128180749-65ac772f1528
	github.com/egoist/mygo v0.8.3
	orb.local/core v0.0.0
)

require (
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace orb.local/core => ../../packages/core
