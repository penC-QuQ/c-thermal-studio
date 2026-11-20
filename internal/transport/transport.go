package transport

import "time"

const (
	DefaultVID uint16 = 0xFFE7
	DefaultPID uint16 = 0x0721

	ThermalWinUSBGUID = "{CDB3B5AD-293B-4663-AA36-1AAE46463776}"
	USBDeviceGUID     = "{A5DCBF10-6530-11D2-901F-00C04FB951ED}"

	SessionRequestCode byte   = 0x18
	SessionOpDetach    uint16 = 0
	SessionOpAttach    uint16 = 1
	SessionOpKeepalive uint16 = 2

	SessionHeartbeatInterval = time.Second
	DefaultPipeTimeoutMS     = uint32(2000)
)

// Options 配置设备匹配、会话握手与管道超时。
type Options struct {
	VID           uint16
	PID           uint16
	AttachSession *bool
	TimeoutMS     uint32
}
