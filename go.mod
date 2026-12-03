module gotero

go 1.27.3

require (
	github.com/BurntSushi/toml v1.6.0
	github.com/dop251/goja v0.0.0-20261108153707-d8dfb4d8b999
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.8.3
	github.com/mozillazg/go-pinyin v0.21.0
	golang.org/x/net v0.59.0
	golang.org/x/text v0.43.0
)

require (
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/image v0.46.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

replace github.com/dop251/goja => ./third_party/goja
