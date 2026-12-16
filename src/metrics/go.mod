module github.com/alsotoes/momo/src/metrics

go 1.26.2

require (
	github.com/alsotoes/momo v0.0.0-20261216005303-7f2c3fc7647f
	github.com/alsotoes/momo/src/common v0.0.0-20260610224110-df9547453bcd
	github.com/shirou/gopsutil/v3 v3.24.5
	go.etcd.io/bbolt v1.5.1
	go.uber.org/goleak v1.3.0
)

require (
	github.com/go-ole/go-ole v1.2.6 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/power-devops/perfstat v0.0.0-20210106213030-5aafc221ea8c // indirect
	github.com/shoenig/go-m1cpu v0.1.6 // indirect
	github.com/tklauser/go-sysconf v0.3.12 // indirect
	github.com/tklauser/numcpus v0.6.1 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	golang.org/x/sys v0.51.0 // indirect
	gopkg.in/ini.v1 v1.68.0 // indirect
)

replace github.com/alsotoes/momo/src/common => ../common

replace github.com/alsotoes/momo/src/transport => ../transport

replace github.com/alsotoes/momo/src/client => ../client
