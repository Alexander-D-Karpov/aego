package platform

import "sync/atomic"

type AppMetadata struct {
	Name       string
	Version    string
	Identifier string
}

var appMeta atomic.Pointer[AppMetadata]

func SetAppMetadata(m AppMetadata) {
	appMeta.Store(&m)
}

func AppMeta() AppMetadata {
	if v := appMeta.Load(); v != nil {
		return *v
	}
	return AppMetadata{}
}
