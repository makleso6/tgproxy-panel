package domain

const MaxLogSummaryLines = 500

// LogService matches logical names, never a caller-supplied systemd unit.
func (e Engine) LogService(service string) bool {
	switch service {
	case "caddy", "tgwp-agent":
		return e.Valid()
	case "telemt":
		return e == EngineTelemt
	case "tproxy-server", "mtproxy":
		return e == EngineTProxy
	default:
		return false
	}
}
